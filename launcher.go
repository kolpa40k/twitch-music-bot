package main

import (
 "archive/zip"
 "bytes"
 "crypto/sha256"
 _ "embed"
 "fmt"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "syscall"
 "unsafe"
)

//go:embed payload.zip
var payload []byte

func main() { if err:=run(); err!=nil { msg,_:=syscall.UTF16PtrFromString(err.Error()); title,_:=syscall.UTF16PtrFromString("Twitch Music Bot Portable"); syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0,uintptr(unsafe.Pointer(msg)),uintptr(unsafe.Pointer(title)),0x10); os.Exit(1) } }
func run() error {
 root:=os.Getenv("LOCALAPPDATA"); if root=="" { return fmt.Errorf("LOCALAPPDATA is missing") }
 hash:=sha256.Sum256(payload)
 base:=filepath.Join(root,"TwitchMusicBotPortable")
 if err:=os.MkdirAll(base,0700); err!=nil {return err}
 dir:=filepath.Join(base,fmt.Sprintf("%x",hash[:16]))
 if _,err:=os.Stat(dir); os.IsNotExist(err) {
  tmp,err:=os.MkdirTemp(base,"extract-"); if err!=nil{return err}; defer os.RemoveAll(tmp)
  r,err:=zip.NewReader(bytes.NewReader(payload),int64(len(payload))); if err!=nil{return err}
  allowed:=map[string]bool{"TwitchMusicBot.exe":true,"ffmpeg.exe":true,"WebView2Loader.dll":true}
  for _,f:=range r.File { if !allowed[f.Name] {return fmt.Errorf("Unexpected package entry: %s",f.Name)}; delete(allowed,f.Name); in,err:=f.Open(); if err!=nil{return err}; out,err:=os.OpenFile(filepath.Join(tmp,f.Name),os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600); if err!=nil{in.Close();return err}; _,err=io.Copy(out,in); in.Close(); closeErr:=out.Close(); if err!=nil{return err}; if closeErr!=nil{return closeErr} }
  if len(allowed)!=0{return fmt.Errorf("Incomplete package")}; if err=os.Rename(tmp,dir); err!=nil {if _,e:=os.Stat(dir);e!=nil{return err}}
 } else if err!=nil {return err}
 for _,name:=range []string{"TwitchMusicBot.exe","ffmpeg.exe","WebView2Loader.dll"} {if _,err:=os.Stat(filepath.Join(dir,name));err!=nil{return fmt.Errorf("Missing extracted file %s: %w",name,err)}}
 cmd:=exec.Command(filepath.Join(dir,"TwitchMusicBot.exe"),os.Args[1:]...); cmd.Dir=dir; cmd.Env=append(os.Environ(),"TMB_FFMPEG="+filepath.Join(dir,"ffmpeg.exe")); return cmd.Run()
}
