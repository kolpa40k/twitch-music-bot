package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"apptrix.org/components/widget/webview"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Application metadata.
const (
	AppName        = "Twitch Music Bot"
	AppVersion     = "1.0"
	AppAuthor      = "kolpa40k"
	appWindowTitle = AppName + " v" + AppVersion
)

//go:embed appicon.png
var appIconBytes []byte

func main() {
	a := app.NewWithID("local.twitchmusic.bot")
	appIcon := fyne.NewStaticResource("appicon.png", appIconBytes)
	a.SetIcon(appIcon)
	w := a.NewWindow(appWindowTitle)
	w.Resize(fyne.NewSize(1280, 800))
	fail := func(e error) {
		if e != nil {
			dialog.ShowError(e, w)
		}
	}
	root, e := os.UserConfigDir()
	if e != nil {
		panic(e)
	}
	dir := filepath.Join(root, "TwitchMusicBot")
	if e = os.MkdirAll(dir, 0700); e != nil {
		panic(e)
	}
	configPath := filepath.Join(dir, "config.json")
	cfg := defaultConfig()
	if b, e := os.ReadFile(configPath); e == nil {
		if e = json.Unmarshal(b, &cfg); e != nil {
			w.SetContent(widget.NewLabel("Ошибка config.json: " + e.Error()))
			w.ShowAndRun()
			return
		}
	} else if !os.IsNotExist(e) {
		panic(e)
	}
	store, e := openStore(filepath.Join(dir, "queue.json"))
	if e != nil {
		w.SetContent(widget.NewLabel("Ошибка queue.json: " + e.Error()))
		w.ShowAndRun()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	metadata := newMetadata()
	go metadata.run(ctx, store)
	if _, err := proxyAddress(cfg.Proxy); err == nil {
		metadata.setProxy(cfg.Proxy)
	}
	stopOverlay := startOverlay(store, metadata, configPath)
	defer stopOverlay()
	defer desktopCapture.stop()
	status := widget.NewLabel("Twitch: не подключён")
	status.Wrapping = fyne.TextWrapWord
	playerStatus := widget.NewLabel("Плеер не подключён")
	playerStatus.Wrapping = fyne.TextWrapWord
	position := widget.NewLabel("0:00 / 0:00")
	clock := func(t float64) string { n := int(t); return fmt.Sprintf("%d:%02d", n/60, n%60) }
	current := widget.NewLabel("Сейчас: —")
	current.Wrapping = fyne.TextWrapWord
	counts := widget.NewLabel("")
	input := widget.NewEntry()
	input.SetPlaceHolder("https://www.youtube.com/watch?v=...")
	client := widget.NewEntry()
	client.SetText(cfg.ClientID)
	client.SetPlaceHolder("Client ID из Twitch Developer Console")
	proxy := widget.NewEntry()
	proxy.SetText(cfg.Proxy)
	title := widget.NewEntry()
	title.SetText(cfg.RewardTitle)
	cost := widget.NewEntry()
	cost.SetText(strconv.Itoa(cfg.Cost))
	readConfig := func() (Config, error) {
		n, e := strconv.Atoi(strings.TrimSpace(cost.Text))
		if e != nil || n < 1 || n > 1000000000 {
			return Config{}, fmt.Errorf("Стоимость: целое число от 1 до 1000000000")
		}
		v := Config{ClientID: strings.TrimSpace(client.Text), Proxy: strings.TrimSpace(proxy.Text), RewardTitle: strings.TrimSpace(title.Text), Cost: n}
		if len([]rune(v.RewardTitle)) < 1 || len([]rune(v.RewardTitle)) > 45 {
			return Config{}, fmt.Errorf("Название награды: 1–45 символов")
		}
		return v, writeJSON(configPath, v)
	}
	var shown []Track
	var shownMeta []VideoMeta
	var watchRev uint64
	var watching bool
	var watchInfo WatchInfo
	var watchStatus = "Плеер не запущен"
	var refreshMode func(State)
	var seek *float64
	var updatingSeek bool
	var seekBar = widget.NewSlider(0, 1)
	seekBar.Step = 0.001
	seekBar.Disable()
	seekBar.OnChanged = func(v float64) {
		if !updatingSeek && watchInfo.Duration > 0 {
			n := v * watchInfo.Duration
			seek = &n
		}
	}
	thumb := canvas.NewImageFromResource(theme.FileImageIcon())
	thumb.FillMode = canvas.ImageFillContain
	thumb.SetMinSize(fyne.NewSize(96, 54))
	var thumbID string
	var thumbLoaded bool
	var selected string
	queue := widget.NewList(func() int { return len(shown) }, func() fyne.CanvasObject {
		img := canvas.NewImageFromResource(theme.FileImageIcon())
		img.FillMode = canvas.ImageFillContain
		img.SetMinSize(fyne.NewSize(64, 40))
		label := widget.NewLabel("Трек")
		label.Truncation = fyne.TextTruncateEllipsis
		return container.NewBorder(nil, nil, img, nil, label)
	}, func(i widget.ListItemID, obj fyne.CanvasObject) {
		if i >= 0 && i < len(shown) {
			t := shown[i]
			m := shownMeta[i]
			name := m.Title
			if name == "" {
				name = t.Video
			}
			row := obj.(*fyne.Container)
			// Border layout stores center before its edge objects.
			for _, child := range row.Objects {
				switch c := child.(type) {
				case *widget.Label:
					c.SetText(fmt.Sprintf("%02d. %s  |  %s", i+1, name, t.User))
				case *canvas.Image:
					c.Resource = theme.FileImageIcon()
					if len(m.Thumbnail) > 0 {
						c.Resource = fyne.NewStaticResource(t.Video+".jpg", m.Thumbnail)
					}
					c.Refresh()
				}
			}
		}
	})
	queue.OnSelected = func(i widget.ListItemID) {
		if i >= 0 && i < len(shown) {
			selected = shown[i].ID
		}
	}
	queue.OnUnselected = func(i widget.ListItemID) { selected = "" }
	refreshUI := func() {
		s := store.snapshot()
		if refreshMode != nil {
			refreshMode(s)
			s = store.snapshot()
		}
		if s.Current == nil {
			current.SetText("Сейчас: —")
			if thumbID != "" {
				thumbID = ""
				thumbLoaded = false
				thumb.Resource = theme.FileImageIcon()
				thumb.Refresh()
			}
		} else {
			mode := "воспроизведение запрошено"
			if s.Paused {
				mode = "пауза"
			}
			name := s.Current.Video
			m := metadata.get(s.Current.Video)
			if m.Title != "" {
				name = m.Title
			}
			if thumbID != s.Current.Video || thumbLoaded != (len(m.Thumbnail) > 0) {
				thumbID = s.Current.Video
				thumbLoaded = len(m.Thumbnail) > 0
				thumb.Resource = theme.FileImageIcon()
				if thumbLoaded {
					thumb.Resource = fyne.NewStaticResource(thumbID+".jpg", m.Thumbnail)
				}
				thumb.Refresh()
			}
			if watching && watchRev == s.Revision && watchInfo.State == "playing" {
				mode = "играет"
			}
			if watching && watchRev == s.Revision && watchInfo.State == "paused" {
				mode = "пауза"
			}
			current.SetText(fmt.Sprintf("Сейчас: %s • %s (%s)", name, s.Current.User, mode))
		}
		updatingSeek = true
		if watching && s.Current != nil && watchRev == s.Revision && watchInfo.Duration > 0 {
			position.SetText(clock(watchInfo.Position) + " / " + clock(watchInfo.Duration))
			seekBar.Enable()
			if seek == nil {
				seekBar.SetValue(min(1, watchInfo.Position/watchInfo.Duration))
			}
		} else {
			position.SetText("0:00 / 0:00")
			seekBar.Disable()
			seekBar.SetValue(0)
		}
		updatingSeek = false
		playerStatus.SetText(watchStatus)
		counts.SetText(fmt.Sprintf("В очереди: %d   •   Ожидают обработки баллов: %d", len(s.Queue), len(s.Settlements)))
		nextMeta := make([]VideoMeta, len(s.Queue))
		for i, t := range s.Queue {
			nextMeta[i] = metadata.get(t.Video)
		}
		changed := len(shown) != len(s.Queue)
		if !changed {
			for i := range shown {
				if shown[i].ID != s.Queue[i].ID || shownMeta[i].Title != nextMeta[i].Title || len(shownMeta[i].Thumbnail) != len(nextMeta[i].Thumbnail) {
					changed = true
					break
				}
			}
		}
		if changed {
			old := selected
			queue.UnselectAll()
			shown = s.Queue
			shownMeta = nextMeta
			queue.Refresh()
			for i, t := range shown {
				if t.ID == old {
					queue.Select(i)
					break
				}
			}
		}
	}
	action := func(fn func() error) { fail(fn()); refreshUI() }
	add := func() {
		id, e := parseVideo(input.Text)
		if e != nil {
			fail(e)
			return
		}
		action(func() error {
			e := store.add(Track{ID: randomID(), Video: id, URL: input.Text, User: "Стример"})
			if e == nil {
				input.SetText("")
			}
			return e
		})
	}
	input.OnSubmitted = func(string) { add() }
	choose := func(fn func(string) error) {
		if selected == "" {
			fail(fmt.Errorf("Выбери трек из очереди"))
			return
		}
		action(func() error { return fn(selected) })
	}
	volume := widget.NewSlider(0, 100)
	volume.Step = 5
	volume.SetValue(float64(store.snapshot().Volume))
	volumeLabel := widget.NewLabel(fmt.Sprintf("%d%%", store.snapshot().Volume))
	volume.OnChanged = func(v float64) {
		volumeLabel.SetText(fmt.Sprintf("%d%%", int(v)))
		if e := store.volume(int(v)); e != nil {
			fail(e)
		}
	}
	var workerCancel context.CancelFunc
	var busy bool
	connect := widget.NewButton("Подключить Twitch", nil)
	disconnect := widget.NewButton("Отключить", nil)
	disconnect.Disable()
	connect.OnTapped = func() {
		if busy {
			return
		}
		v, e := readConfig()
		if e != nil {
			fail(e)
			return
		}
		if v.ClientID == "" {
			fail(fmt.Errorf("Введи Client ID"))
			return
		}
		workerCtx, stop := context.WithCancel(ctx)
		workerCancel = stop
		busy = true
		connect.Disable()
		disconnect.Enable()
		status.SetText("Twitch: подключение…")
		t := newTwitch(v, filepath.Join(dir, "token.json"), store, func(s string) { fyne.Do(func() { status.SetText(s) }) }, func(link, code string) {
			fyne.Do(func() {
				status.SetText("Twitch: код авторизации " + code)
				entry := widget.NewEntry()
				entry.SetText(code)
				entry.Disable()
				dialog.ShowCustom("Авторизация Twitch: введи этот код в браузере", "Закрыть", container.NewVBox(entry, widget.NewButton("Открыть Twitch", func() {
					u, e := url.Parse(link)
					if e == nil {
						fail(a.OpenURL(u))
					}
				})), w)
				u, e := url.Parse(link)
				if e == nil {
					fail(a.OpenURL(u))
				}
			})
		})
		go func() {
			e := t.run(workerCtx)
			fyne.Do(func() {
				busy = false
				workerCancel = nil
				connect.Enable()
				disconnect.Disable()
				if workerCtx.Err() != nil {
					status.SetText("Twitch: отключён")
				} else if e != nil {
					status.SetText("Twitch: " + e.Error())
					fail(e)
				} else {
					status.SetText("Twitch: отключён")
				}
			})
		}()
	}
	disconnect.OnTapped = func() {
		if workerCancel != nil {
			workerCancel()
			disconnect.Disable()
			status.SetText("Twitch: отключение…")
		}
	}
	var view webview.WebView
	var activeProxy string
	var opening bool
	var requestInFlight bool
	var serial uint64
	var homeMode bool
	var loaded bool
	var lastPaused bool
	var lastVolume = -1
	var forcePlay bool
	var playSerial uint64
	var commandUntil time.Time
	var mediaErrorSince time.Time
	placeholder := widget.NewLabel("Встроенный YouTube • WebView2\nПодключи Happ и нажми «Запустить плеер».")
	placeholder.Wrapping = fyne.TextWrapWord
	playerHost := container.NewStack(placeholder)
	openPlayer := widget.NewButton("Запустить плеер", nil)
	homeButton := widget.NewButton("YouTube / аккаунт", nil)
	homeButton.Disable()
	doneButton := widget.NewButton("Трек сыграл", nil)
	doneButton.Disable()
	var playButton, pauseButton, retryButton, skipButton *widget.Button
	resetWatch := func() {
		desktopCapture.stop()
		serial++ // ignore late asynchronous script results
		requestInFlight = false
		watching = false
		loaded = false
		watchInfo = WatchInfo{}
		seek = nil
		lastVolume = -1
		forcePlay = true
		playSerial++
		commandUntil = time.Now().Add(watchLoadTimeout)
		mediaErrorSince = time.Time{}
	}
	homeURL, _ := url.Parse("https://www.youtube.com/")
	openHome := func() {
		if view == nil {
			return
		}
		resetWatch()
		homeMode = true
		view.Load(homeURL)
		watchStatus = "YouTube • аккаунт / главная. Нажми «Играть», чтобы вернуться к очереди."
	}
	loadTrack := func(s State) {
		if view == nil || s.Current == nil {
			return
		}
		u, e := watchURL(s.Current.Video)
		if e != nil {
			fail(e)
			return
		}
		resetWatch()
		homeMode = false
		watching = true
		watchRev = s.Revision
		lastPaused = s.Paused
		watchStatus = "Загрузка обычной страницы YouTube…"
		view.Load(u)
	}
	refreshMode = func(s State) {
		if view == nil {
			return
		}
		if homeMode {
			doneButton.Disable()
			return
		}
		if s.Current == nil {
			if watching {
				openHome()
				homeMode = false
				watchStatus = "Очередь пуста. Добавь трек."
			}
			doneButton.Disable()
			return
		}
		doneButton.Enable()
		if !watching || watchRev != s.Revision {
			loadTrack(s)
			return
		}
		if requestInFlight {
			return
		}
		if view.Loading() {
			if time.Now().After(commandUntil) {
				watchStatus = "YouTube долго загружается. Проверь Happ или повтори трек."
			}
			return
		}
		executor, ok := view.(interface {
			ExecuteScript(string, func(string, error))
		})
		if !ok {
			watchStatus = "Нет моста WebView2. Пересобери через build.bat."
			return
		}
		if lastPaused != s.Paused {
			forcePlay = true
			playSerial++
			commandUntil = time.Now().Add(watchLoadTimeout)
			lastPaused = s.Paused
		}
		cmd := WatchCommand{Video: s.Current.Video, Revision: s.Revision, Paused: s.Paused, Volume: s.Volume, PlaySerial: playSerial, ApplyPlay: forcePlay, ApplyVolume: lastVolume != s.Volume, Seek: seek}
		requestInFlight = true
		ticket := serial
		rev := s.Revision
		executor.ExecuteScript(watchScript(cmd), func(raw string, err error) {
			if ctx.Err() != nil || ticket != serial {
				return
			}
			requestInFlight = false
			now := store.snapshot()
			if now.Current == nil || now.Revision != rev {
				return
			}
			if err != nil {
				watchStatus = "WebView2: " + err.Error()
				return
			}
			var i WatchInfo
			if err = json.Unmarshal([]byte(raw), &i); err != nil || i.State == "" {
				watchStatus = "Ожидаем ответ YouTube…"
				return
			}
			watchInfo = i
			watchStatus = watchMessage(i)
			if i.Video == cmd.Video && i.State != "waiting" && i.State != "ad" && i.State != "different" {
				loaded = true
				if cmd.ApplyVolume {
					lastVolume = cmd.Volume
				}
				if cmd.Seek != nil && seek == cmd.Seek {
					seek = nil
				}
				if cmd.ApplyPlay && now.Paused == cmd.Paused && playSerial == cmd.PlaySerial && ((cmd.Paused && i.State == "paused") || (!cmd.Paused && i.State == "playing") || i.State == "blocked" || time.Now().After(commandUntil)) {
					forcePlay = false
				}
			}
			if !loaded && time.Now().After(commandUntil) && (i.State == "waiting" || i.State == "different") {
				watchStatus = "Видео не загрузилось. Повтори или пропусти с возвратом."
			}
			if watchComplete(now, rev, i) {
				if e := store.finish(rev, "FULFILLED"); e != nil {
					watchStatus = e.Error()
				}
				return
			}
			if i.Video == cmd.Video && i.State == "error" {
				if mediaErrorSince.IsZero() {
					mediaErrorSince = time.Now()
				}
				if time.Since(mediaErrorSince) > 8*time.Second {
					if e := store.finish(rev, "CANCELED"); e != nil {
						watchStatus = e.Error()
					} else {
						watchStatus = "Видео не воспроизводится; возврат баллов поставлен в очередь."
					}
				}
			} else {
				mediaErrorSince = time.Time{}
			}
		})
	}
	homeButton.OnTapped = func() {
		if e := store.pause(); e != nil {
			fail(e)
			return
		}
		openHome()
		refreshUI()
	}
	doneButton.OnTapped = func() {
		s := store.snapshot()
		if s.Current == nil {
			return
		}
		rev := s.Revision
		dialog.ShowConfirm("Трек завершён?", "Подтверди, только если ролик действительно проигран.", func(ok bool) {
			if ok {
				action(func() error { return store.finish(rev, "FULFILLED") })
			}
		}, w)
	}
	openPlayer.OnTapped = func() {
		if opening {
			return
		}
		v, e := readConfig()
		if e != nil {
			fail(e)
			return
		}
		if view != nil && v.Proxy != activeProxy {
			fail(fmt.Errorf("Прокси сохранён. Перезапусти приложение для его применения."))
			return
		}
		opening = true
		openPlayer.Disable()
		go func() {
			e := checkProxy(v.Proxy)
			fyne.Do(func() {
				if ctx.Err() != nil {
					return
				}
				opening = false
				openPlayer.Enable()
				if e != nil {
					fail(e)
					return
				}
				if view == nil {
					if e := configureWebView(v.Proxy, dir); e != nil {
						fail(e)
						return
					}
					native, e := webview.New(w)
					if e != nil {
						fail(e)
						return
					}
					view = native
					activeProxy = v.Proxy
					metadata.setProxy(v.Proxy)
					playerHost.Objects = []fyne.CanvasObject{view}
					playerHost.Refresh()
					openPlayer.SetText("Перезагрузить плеер")
					homeButton.Enable()
				}
				s := store.snapshot()
				if s.Current != nil {
					loadTrack(s)
				} else {
					openHome()
					homeMode = false
					watchStatus = "Плеер готов. Добавь трек и нажми «Играть»."
				}
				refreshUI()
			})
		}()
	}
	playButton = widget.NewButton("Играть", func() {
		if e := store.play(); e != nil {
			fail(e)
			return
		}
		s := store.snapshot()
		if view == nil {
			openPlayer.OnTapped()
			return
		}
		if s.Current == nil {
			homeMode = false
			watchStatus = "Очередь пуста. Добавь трек."
		} else if homeMode || watchInfo.State == "different" || !watching {
			loadTrack(s)
		} else {
			forcePlay = true
			playSerial++
			commandUntil = time.Now().Add(watchLoadTimeout)
		}
		refreshUI()
	})
	playButton.Importance = widget.HighImportance
	pauseButton = widget.NewButton("Пауза", func() { forcePlay = true; playSerial++; action(store.pause) })
	retryButton = widget.NewButton("Повторить", func() {
		if e := store.retry(); e != nil {
			fail(e)
			return
		}
		if view != nil {
			loadTrack(store.snapshot())
		}
		refreshUI()
	})
	skipButton = widget.NewButton("Пропуск / возврат", func() {
		s := store.snapshot()
		if s.Current == nil {
			return
		}
		homeMode = false
		action(func() error { return store.finish(s.Revision, "CANCELED") })
	})
	controls := container.NewGridWithColumns(4, playButton, pauseButton, retryButton, skipButton)
	edit := container.NewGridWithColumns(4, widget.NewButton("Выше", func() { choose(func(id string) error { return store.move(id, -1) }) }), widget.NewButton("Ниже", func() { choose(func(id string) error { return store.move(id, 1) }) }), widget.NewButton("Удалить", func() { choose(store.remove) }), widget.NewButton("Очистить", func() {
		dialog.ShowConfirm("Очистить очередь", "Удалить ожидающие треки и вернуть баллы?", func(ok bool) {
			if ok {
				action(store.clear)
			}
		}, w)
	}))
	top := container.NewVBox(widget.NewLabelWithStyle(AppName+"  /  v"+AppVersion+"  •  by "+AppAuthor, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), status, playerStatus, container.NewBorder(nil, nil, thumb, nil, current), controls, container.NewBorder(nil, nil, widget.NewLabel("Громкость"), volumeLabel, volume), widget.NewSeparator(), container.NewBorder(nil, nil, nil, widget.NewButton("Добавить", add), input), counts)
	queueTab := container.NewBorder(top, edit, nil, nil, queue)
	settings := container.NewVBox(widget.NewForm(widget.NewFormItem("Twitch Client ID", client), widget.NewFormItem("Название награды", title), widget.NewFormItem("Баллов", cost), widget.NewFormItem("Прокси Happ", proxy)), container.NewGridWithColumns(2, connect, disconnect), widget.NewLabel("После изменения прокси перезапусти приложение."), widget.NewButton("Сохранить настройки", func() { _, e := readConfig(); fail(e) }), widget.NewLabel("Данные: "+dir))
	tabs := container.NewAppTabs(container.NewTabItem("Очередь", queueTab), container.NewTabItem("Настройки", container.NewVScroll(settings)))
	playerPanel := container.NewBorder(container.NewVBox(widget.NewLabelWithStyle("YouTube • встроенный плеер", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), container.NewGridWithColumns(2, openPlayer, homeButton)), container.NewVBox(position, seekBar, doneButton, widget.NewLabel("Если автозапуск заблокирован, нажми ▶ внутри видео.")), nil, nil, playerHost)
	split := container.NewHSplit(tabs, playerPanel)
	split.Offset = 0.48
	w.SetContent(split)
	w.SetCloseIntercept(func() {
		cancel()
		desktopCapture.stop()
		if view != nil {
			view.Close()
		}
		w.Close()
	})
	refreshUI()
	go func() {
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				fyne.Do(refreshUI)
			}
		}
	}()

	// WGC runs outside the GUI. Query only the video rectangle, never capture screenshots.
	var rectBusy bool
	checkCapture := func() {
		if ctx.Err() != nil || !overlayFrames.requested() || view == nil || homeMode || !watching || view.Loading() {
			desktopCapture.stop()
			return
		}
		s := store.snapshot()
		if s.Current == nil {
			desktopCapture.stop()
			return
		}
		if rectBusy {
			return
		}
		bridge, ok := view.(interface {
			ExecuteScript(string, func(string, error))
		})
		if !ok {
			desktopCapture.stop()
			return
		}
		ticket := serial
		id, rev := s.Current.ID, s.Revision
		rectBusy = true
		bridge.ExecuteScript(frameScript(s.Current.Video), func(raw string, e error) {
			rectBusy = false
			n := store.snapshot()
			if ctx.Err() != nil || serial != ticket || homeMode || view.Loading() || n.Current == nil || n.Current.ID != id || n.Revision != rev {
				desktopCapture.stop()
				return
			}
			var r frameRect
			if e != nil || json.Unmarshal([]byte(raw), &r) != nil || r.W <= 0 || r.H <= 0 {
				desktopCapture.stop()
				return
			}
			h, cw, ch, e := captureWindow(appWindowTitle)
			if e != nil {
				desktopCapture.stop()
				return
			}
			pos := a.Driver().AbsolutePositionForObject(view)
			size := view.Size()
			x, y := w.Canvas().PixelCoordinateForPosition(pos)
			x2, y2 := w.Canvas().PixelCoordinateForPosition(fyne.NewPos(pos.X+size.Width, pos.Y+size.Height))
			g, e := makeGeometry(h, cw, ch, x, y, x2-x, y2-y, r)
			if e != nil {
				desktopCapture.stop()
				return
			}
			desktopCapture.update(ctx, captureKey{Geometry: g, ID: id, Revision: rev})
		})
	}
	go func() {
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				fyne.DoAndWait(checkCapture)
			}
		}
	}()
	w.ShowAndRun()
}
