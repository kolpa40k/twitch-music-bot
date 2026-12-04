// Creates a project-local copy of the pinned Apptrix module, adding a Windows
// ExecuteScript bridge. The Go module cache is never modified.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const module = "apptrix.org/components@v0.0.0-20261204204539-753c10bc23b8"

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func appendFile(path, data string) {
	f, e := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	must(e)
	_, e = f.WriteString("\n" + data + "\n")
	must(e)
	must(f.Close())
}
func main() {
	cmd := exec.Command("go", "mod", "download", "-json", module)
	cmd.Stderr = os.Stderr
	b, e := cmd.Output()
	if e != nil {
		fmt.Println(string(b))
		must(e)
	}
	var m struct{ Dir, Error string }
	must(json.Unmarshal(b, &m))
	if m.Dir == "" {
		panic(m.Error)
	}
	dest := ".webview-patched"
	tmp := dest + "-tmp"
	must(os.RemoveAll(tmp))
	must(filepath.WalkDir(m.Dir, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(m.Dir, path)
		if e != nil {
			return e
		}
		target := filepath.Join(tmp, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unexpected module file: %s", path)
		}
		in, e := os.Open(path)
		if e != nil {
			return e
		}
		defer in.Close()
		out, e := os.Create(target)
		if e != nil {
			return e
		}
		_, e = io.Copy(out, in)
		ce := out.Close()
		if e != nil {
			return e
		}
		return ce
	}))
	dir := filepath.Join(tmp, "widget", "webview")
	// Use a separate header declaration in the cgo preamble rather than modifying the public interface.
	g := filepath.Join(dir, "webview_windows.go")
	data, e := os.ReadFile(g)
	must(e)
	text := string(data)
	marker := "#include \"webview_windows.h\""
	if strings.Count(text, marker) != 1 {
		panic("unexpected upstream Go source")
	}
	text = strings.Replace(text, marker, marker+"\nint TMB_ExecuteScript(WebViewInstance *inst, const char *script, uintptr_t request);", 1)
	text = strings.Replace(text, "\"image\"", "\"image\"\n \"fmt\"\n \"sync/atomic\"\n \"time\"", 1)
	must(os.WriteFile(g, []byte(text), 0644))
	appendFile(g, goBridge)
	c := filepath.Join(dir, "webview_windows.c")
	data, e = os.ReadFile(c)
	must(e)
	if !strings.Contains(string(data), "static wchar_t *utf8_to_wide") || !strings.Contains(string(data), "*webView;") {
		panic("unexpected upstream C source")
	}
	appendFile(c, cBridge)
	must(os.RemoveAll(dest))
	must(os.Rename(tmp, dest))
	cmd = exec.Command("go", "mod", "edit", "-replace=apptrix.org/components=./"+dest)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	must(cmd.Run())
	fmt.Println("Local WebView2 ExecuteScript bridge ready.")
}

const goBridge = `
var tmbRequests sync.Map
var tmbSequence atomic.Uint64
// ExecuteScript executes in the top-level document; the result is JSON.
// The callback is delivered on Fyne's UI goroutine.
func (w *webView) ExecuteScript(script string, callback func(string, error)) {
 if !w.created || w.inst == nil {callback("", fmt.Errorf("WebView not ready")); return}
 id:=uintptr(tmbSequence.Add(1))
 tmbRequests.Store(id,callback)
 time.AfterFunc(8*time.Second,func(){if cb,ok:=tmbRequests.LoadAndDelete(id);ok {fyne.Do(func(){cb.(func(string,error))("",fmt.Errorf("WebView script timeout"))})}})
 cs:=C.CString(script);defer C.free(unsafe.Pointer(cs))
 if C.TMB_ExecuteScript(w.inst,cs,C.uintptr_t(id))==0 {
  if cb,ok:=tmbRequests.LoadAndDelete(id);ok {cb.(func(string,error))("",fmt.Errorf("WebView not ready"))}
 }
}
//export goTMBScriptResult
func goTMBScriptResult(id C.uintptr_t, success C.int, value *C.char) {
 cb,ok:=tmbRequests.LoadAndDelete(uintptr(id));if !ok {return}
 text:=C.GoString(value)
 fyne.Do(func(){if success==0 {cb.(func(string,error))("",fmt.Errorf("WebView ExecuteScript failed"))}else{cb.(func(string,error))(text,nil)}})
}
`
const cBridge = `
/* Twitch Music Bot local extension: asynchronous ICoreWebView2::ExecuteScript. */
extern void goTMBScriptResult(uintptr_t id, int success, char *value);
typedef struct { void **vt; LONG refs; uintptr_t id; } TMBHandler;
static const GUID TMB_IID={0x49511172,0xcc67,0x4bca,{0x99,0x23,0x13,0x71,0x12,0xf4,0xc4,0xcc}};
static HRESULT STDMETHODCALLTYPE TMB_Query(TMBHandler *h,const GUID *iid,void **out){
 if(!out)return E_POINTER; *out=NULL;
 if(!IsEqualGUID(iid,&IID_IUnknown_local)&&!IsEqualGUID(iid,&TMB_IID))return E_NOINTERFACE;
 *out=h; InterlockedIncrement(&h->refs); return S_OK;
}
static ULONG STDMETHODCALLTYPE TMB_AddRef(TMBHandler *h){return InterlockedIncrement(&h->refs);}
static ULONG STDMETHODCALLTYPE TMB_Release(TMBHandler *h){LONG n=InterlockedDecrement(&h->refs);if(!n)free(h);return n;}
static HRESULT STDMETHODCALLTYPE TMB_Invoke(TMBHandler *h,HRESULT errorCode,const wchar_t *result){
 char *s=wide_to_utf8(result);goTMBScriptResult(h->id,SUCCEEDED(errorCode),s);free(s);return S_OK;
}
static void *TMB_vtbl[]={TMB_Query,TMB_AddRef,TMB_Release,TMB_Invoke};
int TMB_ExecuteScript(WebViewInstance *inst,const char *script,uintptr_t request){
 if(!inst||!inst->ready||!inst->webView||inst->isLoading)return 0;
 wchar_t *wide=utf8_to_wide(script);if(!wide)return 0;
 TMBHandler *h=calloc(1,sizeof(*h));if(!h){free(wide);return 0;}
 h->vt=TMB_vtbl;h->refs=1;h->id=request;
 HRESULT hr=((HRESULT (STDMETHODCALLTYPE *)(void *,const wchar_t *,void *))VTBL(inst->webView)[29])(inst->webView,wide,h);
 free(wide);TMB_Release(h);return SUCCEEDED(hr);
}
`
