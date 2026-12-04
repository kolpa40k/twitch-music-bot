package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

const scope = "channel:manage:redemptions"
const rewardPath = "https://api.twitch.tv/helix/channel_points/custom_rewards"

type Config struct {
	ClientID    string `json:"client_id"`
	Proxy       string `json:"proxy"`
	Browser     string `json:"browser"`
	RewardTitle string `json:"reward_title"`
	Cost        int    `json:"cost"`
}

func defaultConfig() Config {
	return Config{Proxy: "socks5://127.0.0.1:10808", RewardTitle: "Заказать музыку (YouTube)", Cost: 500}
}

type Token struct {
	Access   string `json:"access_token"`
	Refresh  string `json:"refresh_token"`
	ClientID string `json:"client_id"`
}
type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string   { return fmt.Sprintf("Twitch HTTP %d: %s", e.Code, e.Message) }
func codeIs(e error, code int) bool { var a *APIError; return errors.As(e, &a) && a.Code == code }

type Twitch struct {
	cfg                   Config
	token                 Token
	tokenPath             string
	http                  *http.Client
	store                 *Store
	userID, login, reward string
	status                func(string)
	authorize             func(string, string)
}

func newTwitch(cfg Config, path string, s *Store, status func(string), auth func(string, string)) *Twitch {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &Twitch{cfg: cfg, tokenPath: path, http: &http.Client{Transport: tr, Timeout: 15 * time.Second}, store: s, status: status, authorize: auth}
}
func (t *Twitch) request(ctx context.Context, method, endpoint string, body io.Reader, contentType, auth string, out any) error {
	r, e := http.NewRequestWithContext(ctx, method, endpoint, body)
	if e != nil {
		return e
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	if auth != "" {
		r.Header.Set("Authorization", auth)
		r.Header.Set("Client-Id", t.cfg.ClientID)
	}
	resp, e := t.http.Do(r)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if e != nil {
		return e
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var m struct{ Message string }
		json.Unmarshal(b, &m)
		if m.Message == "" {
			m.Message = http.StatusText(resp.StatusCode)
		}
		return &APIError{resp.StatusCode, m.Message}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}
func (t *Twitch) form(ctx context.Context, path string, v url.Values, out any) error {
	return t.request(ctx, "POST", "https://id.twitch.tv/oauth2/"+path, strings.NewReader(v.Encode()), "application/x-www-form-urlencoded", "", out)
}
func (t *Twitch) saveToken(v Token) error {
	if v.Access == "" {
		return errors.New("Twitch не вернул токен")
	}
	v.ClientID = t.cfg.ClientID
	t.token = v
	return writeJSON(t.tokenPath, v)
}
func (t *Twitch) refresh(ctx context.Context) error {
	if t.token.Refresh == "" {
		return errors.New("Нет refresh token")
	}
	var v Token
	e := t.form(ctx, "token", url.Values{"client_id": {t.cfg.ClientID}, "grant_type": {"refresh_token"}, "refresh_token": {t.token.Refresh}}, &v)
	if e != nil {
		return e
	}
	return t.saveToken(v)
}
func wait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
func (t *Twitch) device(ctx context.Context) error {
	var d struct {
		Device   string `json:"device_code"`
		User     string `json:"user_code"`
		URI      string `json:"verification_uri"`
		Interval int    `json:"interval"`
		Expires  int    `json:"expires_in"`
	}
	e := t.form(ctx, "device", url.Values{"client_id": {t.cfg.ClientID}, "scopes": {scope}}, &d)
	if e != nil {
		return e
	}
	if d.Device == "" || d.URI == "" {
		return errors.New("Некорректный ответ Twitch OAuth")
	}
	t.authorize(d.URI, d.User)
	interval := time.Duration(max(d.Interval, 5)) * time.Second
	deadline := time.Now().Add(time.Duration(d.Expires) * time.Second)
	for time.Now().Before(deadline) && wait(ctx, interval) {
		var v Token
		e = t.form(ctx, "token", url.Values{"client_id": {t.cfg.ClientID}, "scopes": {scope}, "device_code": {d.Device}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}, &v)
		if e == nil {
			return t.saveToken(v)
		}
		var a *APIError
		if errors.As(e, &a) {
			switch a.Message {
			case "authorization_pending":
				continue
			case "slow_down":
				interval += 5 * time.Second
				continue
			}
		}
		return e
	}
	return errors.New("Авторизация отменена или код истёк")
}
func (t *Twitch) validate(ctx context.Context) error {
	var v struct {
		ClientID string `json:"client_id"`
		UserID   string `json:"user_id"`
		Login    string
		Scopes   []string
	}
	e := t.request(ctx, "GET", "https://id.twitch.tv/oauth2/validate", nil, "", "OAuth "+t.token.Access, &v)
	if e != nil {
		return e
	}
	if v.ClientID != t.cfg.ClientID || v.UserID == "" {
		return errors.New("Токен принадлежит другому приложению")
	}
	ok := false
	for _, s := range v.Scopes {
		if s == scope {
			ok = true
		}
	}
	if !ok {
		return errors.New("Нет разрешения channel:manage:redemptions")
	}
	t.userID = v.UserID
	t.login = v.Login
	return nil
}
func (t *Twitch) loginFlow(ctx context.Context) error {
	if b, e := os.ReadFile(t.tokenPath); e == nil {
		json.Unmarshal(b, &t.token)
	}
	if t.token.ClientID == t.cfg.ClientID && t.token.Access != "" {
		e := t.validate(ctx)
		if e == nil {
			return nil
		}
		if !codeIs(e, 401) {
			return e
		}
		if e = t.refresh(ctx); e == nil {
			return t.validate(ctx)
		} else if !codeIs(e, 400) && !codeIs(e, 401) {
			return e
		}
	}
	if e := t.device(ctx); e != nil {
		return e
	}
	return t.validate(ctx)
}
func (t *Twitch) api(ctx context.Context, method, path string, q url.Values, body, out any) error {
	var data []byte
	var e error
	if body != nil {
		data, e = json.Marshal(body)
		if e != nil {
			return e
		}
	}
	do := func() error {
		var r io.Reader
		ct := ""
		if data != nil {
			r = bytes.NewReader(data)
			ct = "application/json"
		}
		return t.request(ctx, method, path+"?"+q.Encode(), r, ct, "Bearer "+t.token.Access, out)
	}
	e = do()
	if codeIs(e, 401) {
		if e = t.refresh(ctx); e != nil {
			return e
		}
		e = do()
	}
	return e
}

type Reward struct {
	ID, Title string
	Cost      int
	Input     bool `json:"is_user_input_required"`
	Skip      bool `json:"should_redemptions_skip_request_queue"`
	Enabled   bool `json:"is_enabled"`
}

func (t *Twitch) ensureReward(ctx context.Context) error {
	q := url.Values{"broadcaster_id": {t.userID}, "only_manageable_rewards": {"true"}}
	var result struct{ Data []Reward }
	if e := t.api(ctx, "GET", rewardPath, q, nil, &result); e != nil {
		return e
	}
	for _, r := range result.Data {
		if strings.EqualFold(r.Title, t.cfg.RewardTitle) {
			if !r.Input || r.Skip || !r.Enabled || r.Cost != t.cfg.Cost {
				q.Del("only_manageable_rewards")
				q.Set("id", r.ID)
				if e := t.api(ctx, "PATCH", rewardPath, q, map[string]any{"cost": t.cfg.Cost, "is_user_input_required": true, "prompt": "Вставь ссылку на видео YouTube", "should_redemptions_skip_request_queue": false, "is_enabled": true}, nil); e != nil {
					return e
				}
			}
			t.reward = r.ID
			return nil
		}
	}
	q.Del("only_manageable_rewards")
	result.Data = nil
	e := t.api(ctx, "POST", rewardPath, q, map[string]any{"title": t.cfg.RewardTitle, "cost": t.cfg.Cost, "prompt": "Вставь ссылку на видео YouTube", "is_user_input_required": true, "should_redemptions_skip_request_queue": false, "is_enabled": true}, &result)
	if e != nil {
		return fmt.Errorf("Создание награды (Affiliate/Partner, уникальное название): %w", e)
	}
	if len(result.Data) != 1 || result.Data[0].ID == "" {
		return errors.New("Twitch не вернул ID награды")
	}
	t.reward = result.Data[0].ID
	return nil
}

type Redemption struct {
	ID, Status string
	User       string    `json:"user_name"`
	Input      string    `json:"user_input"`
	At         time.Time `json:"redeemed_at"`
}
type RedemptionPage struct {
	Data       []Redemption
	Pagination struct{ Cursor string }
}

func (t *Twitch) flush(ctx context.Context) error {
	var first error
	for _, a := range t.store.snapshot().Settlements {
		if a.Broadcaster != t.userID {
			if first == nil {
				first = errors.New("Есть возвраты другого Twitch-аккаунта")
			}
			continue
		}
		q := url.Values{"broadcaster_id": {a.Broadcaster}, "reward_id": {a.Reward}, "id": {a.ID}}
		e := t.api(ctx, "PATCH", rewardPath+"/redemptions", q, map[string]string{"status": a.Status}, nil)
		if codeIs(e, 400) {
			var r RedemptionPage
			if t.api(ctx, "GET", rewardPath+"/redemptions", q, nil, &r) == nil && len(r.Data) == 1 && r.Data[0].Status == a.Status {
				e = nil
			}
		}
		if e == nil {
			e = t.store.ack(a.ID)
		}
		if e != nil && first == nil {
			first = e
		}
	}
	return first
}
func (t *Twitch) poll(ctx context.Context) error {
	q := url.Values{"broadcaster_id": {t.userID}, "reward_id": {t.reward}, "status": {"UNFULFILLED"}, "first": {"50"}, "sort": {"OLDEST"}}
	var all []Redemption
	for {
		var r RedemptionPage
		if e := t.api(ctx, "GET", rewardPath+"/redemptions", q, nil, &r); e != nil {
			return e
		}
		all = append(all, r.Data...)
		if r.Pagination.Cursor == "" {
			break
		}
		if q.Get("after") == r.Pagination.Cursor {
			return errors.New("Twitch повторил курсор")
		}
		q.Set("after", r.Pagination.Cursor)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].At.Before(all[j].At) })
	seen := t.store.snapshot().Seen
	for _, r := range all {
		if r.ID == "" || seen[r.ID] {
			continue
		}
		id, _ := parseVideo(r.Input)
		if e := t.store.add(Track{ID: randomID(), Video: id, URL: r.Input, User: r.User, Redemption: r.ID, Broadcaster: t.userID, Reward: t.reward}); e != nil {
			return e
		}
	}
	return nil
}
func (t *Twitch) run(ctx context.Context) error {
	if e := t.loginFlow(ctx); e != nil {
		return e
	}
	t.status("Twitch: @" + t.login + " — настройка награды")
	if e := t.ensureReward(ctx); e != nil {
		return e
	}
	nextValidation := time.Now().Add(time.Hour)
	for ctx.Err() == nil {
		if time.Now().After(nextValidation) {
			e := t.validate(ctx)
			if codeIs(e, 401) {
				if e = t.refresh(ctx); e == nil {
					e = t.validate(ctx)
				}
			}
			if e != nil {
				return e
			}
			nextValidation = time.Now().Add(time.Hour)
		}
		a := t.flush(ctx)
		b := t.poll(ctx)
		if b != nil {
			t.status("Twitch: " + b.Error())
		} else if a != nil {
			t.status("Twitch: ошибка обработки баллов: " + a.Error())
		} else {
			t.status(fmt.Sprintf("Twitch: @%s • %d баллов • подключён", t.login, t.cfg.Cost))
		}
		if !wait(ctx, 5*time.Second) {
			break
		}
	}
	return nil
}
