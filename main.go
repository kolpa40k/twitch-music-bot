package main

import (
	"context"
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
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

func main() {
	a := app.NewWithID("local.twitchmusic.bot")
	w := a.NewWindow("Twitch Music Bot v0.2")
	w.Resize(fyne.NewSize(1200, 760))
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
	p, e := startPlayer(store)
	if e != nil {
		panic(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer p.close()
	status := widget.NewLabel("Twitch: не подключён")
	status.Wrapping = fyne.TextWrapWord
	playerStatus := widget.NewLabel("Плеер не подключён")
	playerStatus.Wrapping = fyne.TextWrapWord
	progress := widget.NewProgressBar()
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
	var selected string
	queue := widget.NewList(func() int { return len(shown) }, func() fyne.CanvasObject { return widget.NewLabel("Трек") }, func(i widget.ListItemID, obj fyne.CanvasObject) {
		if i >= 0 && i < len(shown) {
			t := shown[i]
			obj.(*widget.Label).SetText(fmt.Sprintf("%02d. %s  |  %s", i+1, t.Video, t.User))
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
		if s.Current == nil {
			current.SetText("Сейчас: —")
		} else {
			mode := "воспроизведение запрошено"
			if s.Paused {
				mode = "пауза"
			}
			name := s.Current.Video
			info := p.telemetry()
			if info.Revision == s.Revision && info.Title != "" {
				name = info.Title
			}
			current.SetText(fmt.Sprintf("Сейчас: %s • %s (%s)", name, s.Current.User, mode))
		}
		info := p.telemetry()
		if s.Current != nil && info.Revision == s.Revision && info.Duration > 0 {
			progress.SetValue(min(1, info.Position/info.Duration))
			position.SetText(clock(info.Position) + " / " + clock(info.Duration))
		} else {
			progress.SetValue(0)
			position.SetText("0:00 / 0:00")
		}
		playerStatus.SetText(p.status())
		counts.SetText(fmt.Sprintf("В очереди: %d   •   Ожидают обработки баллов: %d", len(s.Queue), len(s.Settlements)))
		changed := len(shown) != len(s.Queue)
		if !changed {
			for i := range shown {
				if shown[i].ID != s.Queue[i].ID {
					changed = true
					break
				}
			}
		}
		if changed {
			old := selected
			queue.UnselectAll()
			shown = s.Queue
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
	volume.OnChanged = func(v float64) {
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
	placeholder := widget.NewLabel("Встроенный YouTube • WebView2\nПодключи Happ и нажми «Запустить плеер».")
	placeholder.Wrapping = fyne.TextWrapWord
	playerHost := container.NewStack(placeholder)
	openPlayer := widget.NewButton("Запустить плеер", nil)
	openPlayer.OnTapped = func() {
		v, e := readConfig()
		if e != nil {
			fail(e)
			return
		}
		if view != nil && v.Proxy != activeProxy {
			fail(fmt.Errorf("Прокси сохранён. Перезапусти приложение для его применения."))
			return
		}
		openPlayer.Disable()
		go func() {
			e := checkProxy(v.Proxy)
			fyne.Do(func() {
				defer openPlayer.Enable()
				if ctx.Err() != nil {
					return
				}
				if e != nil {
					fail(e)
					return
				}
				if view == nil {
					if e := configureWebView(v.Proxy, dir); e != nil {
						fail(e)
						return
					}
					p.starting()
					native, e := webview.New(w)
					if e != nil {
						fail(e)
						return
					}
					view = native
					activeProxy = v.Proxy
					playerHost.Objects = []fyne.CanvasObject{view}
					playerHost.Refresh()
					openPlayer.SetText("Перезагрузить плеер")
				} else {
					p.starting()
				}
				u, e := url.Parse(p.address)
				if e != nil {
					fail(e)
					return
				}
				view.Load(u)
				refreshUI()
			})
		}()
	}
	controls := container.NewGridWithColumns(4, widget.NewButton("Играть", func() { action(store.play) }), widget.NewButton("Пауза", func() { action(store.pause) }), widget.NewButton("Повторить", func() { action(store.retry) }), widget.NewButton("Пропуск / возврат", func() { action(func() error { return store.finish(store.snapshot().Revision, "CANCELED") }) }))
	edit := container.NewGridWithColumns(4, widget.NewButton("↑ Выше", func() { choose(func(id string) error { return store.move(id, -1) }) }), widget.NewButton("↓ Ниже", func() { choose(func(id string) error { return store.move(id, 1) }) }), widget.NewButton("Удалить", func() { choose(store.remove) }), widget.NewButton("Очистить", func() {
		dialog.ShowConfirm("Очистить очередь", "Удалить ожидающие треки и вернуть баллы?", func(ok bool) {
			if ok {
				action(store.clear)
			}
		}, w)
	}))
	top := container.NewVBox(widget.NewLabelWithStyle("Twitch Music Bot", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), status, playerStatus, current, controls, container.NewBorder(nil, nil, widget.NewLabel("Громкость"), nil, volume), widget.NewSeparator(), container.NewBorder(nil, nil, nil, widget.NewButton("Добавить", add), input), counts)
	queueTab := container.NewBorder(top, edit, nil, nil, queue)
	settings := container.NewVBox(widget.NewForm(widget.NewFormItem("Twitch Client ID", client), widget.NewFormItem("Название награды", title), widget.NewFormItem("Баллов", cost), widget.NewFormItem("Прокси Happ", proxy)), container.NewGridWithColumns(2, connect, disconnect), widget.NewLabel("После изменения прокси перезапусти приложение."), widget.NewButton("Сохранить настройки", func() { _, e := readConfig(); fail(e) }), widget.NewLabel("Данные: "+dir))
	tabs := container.NewAppTabs(container.NewTabItem("Очередь", queueTab), container.NewTabItem("Настройки", container.NewVScroll(settings)))
	playerPanel := container.NewBorder(container.NewVBox(widget.NewLabelWithStyle("YouTube • встроенный плеер", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), openPlayer), container.NewVBox(position, progress, widget.NewLabel("Для запуска нажми кнопку внутри плеера.")), nil, nil, playerHost)
	split := container.NewHSplit(tabs, playerPanel)
	split.Offset = 0.55
	w.SetContent(split)
	w.SetCloseIntercept(func() {
		cancel()
		if view != nil {
			view.Close()
		}
		w.Close()
	})
	refreshUI()
	go func() {
		tick := time.NewTicker(time.Second)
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
	w.ShowAndRun()
}
