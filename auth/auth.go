// Package auth 是登入套件：用 Cloudflare Access 的 Managed OAuth 登入新 Worker（#231 I 節）。
//
// 流程：discovery → dynamic client registration（public client，沒有 client secret）→ 用瀏覽器走授權碼流程，
// PKCE 只用 S256 → APP 收到回呼網址後換 token。之後的請求帶 `Authorization: Bearer oauth:…`；
// 收到 401 時用 refresh token 更新 1 次再重送，refresh token 每次都換新的（rotation）。
//
// 只用標準函式庫的 net/http，不 import MyGO 或 iPhone 版面：Windows APP 之後用同一份程式。
// 秘密資料的儲存（iPhone 是 mygo.Secrets）和打開瀏覽器由平台給。
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNoSecret 是 Secrets 找不到 key 時回傳的錯誤（可以包起來，用 errors.Is 判斷）。
	ErrNoSecret = errors.New("auth: secret not found")
	// ErrLoginRequired 表示沒有登入資料，或 refresh token 被拒：畫面顯示「需要重新登入」。
	ErrLoginRequired = errors.New("auth: login required")
	// ErrStateMismatch 表示回呼的 state 和送出的不同，或沒有進行中的登入。回呼被拒，不換 token。
	ErrStateMismatch = errors.New("auth: callback state mismatch")
)

// Secrets 是秘密資料的儲存。iPhone 用 mygo.Secrets（Keychain）。找不到 key 時回 ErrNoSecret。
type Secrets interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// Config 是 New 的設定。
type Config struct {
	// Resource 是受 Access 保護的新 Worker，例如 https://kuramai-test.azabu-mai.workers.dev。
	Resource string
	// RedirectURI 是回呼網址：「正式」是 kuramai://oauth/callback，「測試」是 kuramai-test://oauth/callback。
	RedirectURI string
	// ClientName 是註冊 client 時給 Access 的名稱。
	ClientName string
	Secrets    Secrets
	// OpenBrowser 打開系統瀏覽器（iPhone 是 mygo.Shell.OpenExternal）。
	OpenBrowser func(url string) error
	// HTTP 送出 Access 和 API 的請求。nil 時用有 30 秒逾時的 client。
	HTTP *http.Client
}

// 存在 Secrets 的 2 個 key。
const (
	sessionKey = "auth-session"
	// pendingKey 存進行中的登入。存在 Secrets 而不是記憶體：使用者在 Safari 登入時，iOS 可能結束 APP。
	pendingKey = "auth-pending"
)

// session 是登入資料。
type session struct {
	ClientID     string    `json:"client_id"`
	RedirectURI  string    `json:"redirect_uri"`
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitzero"`
}

// pending 是送出授權請求後、等回呼時要記住的值。
type pending struct {
	ClientID string `json:"client_id"`
	Verifier string `json:"verifier"`
	State    string `json:"state"`
}

type serverMeta struct {
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	RevocationEndpoint    string   `json:"revocation_endpoint"`
	CodeChallengeMethods  []string `json:"code_challenge_methods_supported"`
}

// Client 管登入資料和帶 token 的請求。可以同時從多個 goroutine 使用。
type Client struct {
	cfg  Config
	http *http.Client

	mu   sync.Mutex
	meta *serverMeta
	// refreshMu 讓同時只有 1 個 refresh。
	refreshMu sync.Mutex
}

// New 建立 Client。登入資料從 cfg.Secrets 讀，所以重開 APP 後仍是登入狀態。
func New(cfg Config) *Client {
	h := cfg.HTTP
	if h == nil {
		h = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{cfg: cfg, http: h}
}

// LoggedIn 回報 Secrets 有沒有可用的登入資料（有 refresh token）。
func (c *Client) LoggedIn() bool {
	s, err := c.load()
	return err == nil && s.RefreshToken != ""
}

// Login 開始登入：需要時註冊 client，記下 PKCE verifier 和 state，再打開瀏覽器。
// 登入在 HandleCallback 收到回呼後完成。
func (c *Client) Login(ctx context.Context) error {
	m, err := c.metadata(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(m.CodeChallengeMethods, "S256") {
		return errors.New("auth: Access 不支援 PKCE S256")
	}
	s, err := c.load()
	if err != nil && !errors.Is(err, ErrLoginRequired) {
		return err
	}
	clientID := s.ClientID
	if clientID == "" || s.RedirectURI != c.cfg.RedirectURI {
		if clientID, err = c.register(ctx, m); err != nil {
			return err
		}
		if err := c.save(session{ClientID: clientID, RedirectURI: c.cfg.RedirectURI}); err != nil {
			return err
		}
	}
	p := pending{ClientID: clientID, Verifier: randomString(48), State: randomString(16)}
	if err := c.setJSON(pendingKey, p); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(p.Verifier))
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {c.cfg.RedirectURI},
		"state":                 {p.State},
		"resource":              {c.cfg.Resource},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	return c.cfg.OpenBrowser(m.AuthorizationEndpoint + "?" + q.Encode())
}

// HandleCallback 處理瀏覽器轉回 APP 的回呼網址：檢查 state，再用授權碼和 PKCE verifier 換 token。
// state 不符或沒有進行中的登入時回 ErrStateMismatch，不換 token。
func (c *Client) HandleCallback(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("auth: 回呼網址無法解析：%w", err)
	}
	q := u.Query()
	var p pending
	if err := c.getJSON(pendingKey, &p); err != nil {
		if errors.Is(err, ErrNoSecret) {
			return ErrStateMismatch
		}
		return err
	}
	if q.Get("state") == "" || q.Get("state") != p.State {
		return ErrStateMismatch
	}
	// state 用過 1 次就作廢，同一個回呼不能再用。
	if err := c.deleteSecret(pendingKey); err != nil {
		return err
	}
	if e := q.Get("error"); e != "" {
		return fmt.Errorf("auth: 授權失敗：%s %s", e, q.Get("error_description"))
	}
	m, err := c.metadata(ctx)
	if err != nil {
		return err
	}
	t, err := c.postToken(ctx, m, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {q.Get("code")},
		"redirect_uri":  {c.cfg.RedirectURI},
		"client_id":     {p.ClientID},
		"resource":      {c.cfg.Resource},
		"code_verifier": {p.Verifier},
	})
	if err != nil {
		return err
	}
	return c.save(t.apply(session{ClientID: p.ClientID, RedirectURI: c.cfg.RedirectURI}))
}

// Logout 刪除 Secrets 的登入資料和進行中的登入。也請 Access 作廢 refresh token，
// 但連不到 Access 時仍登出：作廢只是多一層保護，refresh token 會自己過期。
func (c *Client) Logout(ctx context.Context) error {
	if s, err := c.load(); err == nil && s.RefreshToken != "" {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		c.revoke(rctx, s)
		cancel()
	}
	for _, key := range []string{sessionKey, pendingKey} {
		if err := c.deleteSecret(key); err != nil {
			return err
		}
	}
	return nil
}

// revoke 請 Access 作廢 refresh token。失敗時不回報，見 Logout。
func (c *Client) revoke(ctx context.Context, s session) {
	m, err := c.metadata(ctx)
	if err != nil || m.RevocationEndpoint == "" {
		return
	}
	form := url.Values{"token": {s.RefreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {s.ClientID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.RevocationEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if res, err := c.http.Do(req); err == nil {
		_ = res.Body.Close()
	}
}

// HTTPClient 回傳帶 token 的 HTTP client。沒有登入資料時，請求回 ErrLoginRequired（包在 *url.Error 裡）。
// 不跟著轉址：Access 對沒有 token 的請求可能轉到登入頁。
func (c *Client) HTTPClient() *http.Client {
	return &http.Client{
		Transport:     &transport{c: c},
		Timeout:       c.http.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type transport struct{ c *Client }

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	s, err := t.c.load()
	if err != nil {
		return nil, err
	}
	if s.RefreshToken == "" {
		return nil, ErrLoginRequired
	}
	res, err := t.c.send(req, s.AccessToken)
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		return res, err
	}
	// 401：access token 過期或無效。更新 1 次再重送；重送仍是 401 時照樣回傳，不再更新。
	if req.Body != nil && req.GetBody == nil {
		return res, nil
	}
	token, err := t.c.refresh(req.Context(), s.AccessToken)
	if err != nil {
		_ = res.Body.Close()
		return nil, err
	}
	_ = res.Body.Close()
	return t.c.send(req, token)
}

// send 帶 access token 送出 req 的複本。第 2 次送出時用 GetBody 重新取得內容。
func (c *Client) send(req *http.Request, token string) (*http.Response, error) {
	r := req.Clone(req.Context())
	if req.Body != nil && req.GetBody != nil {
		b, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		r.Body = b
	}
	r.Header.Set("Authorization", "Bearer "+token)
	return c.base().RoundTrip(r)
}

// refresh 用 refresh token 換新的 access token，回傳新的 access token。
// stale 是收到 401 的 access token：Secrets 裡已經是別的 token 時，表示另一個請求剛更新過，直接用它。
// 同時只有 1 個更新，讓每次 rotation 都從最新的 refresh token 開始。2026-11-20 在 kuramai-test 實測（#233）：
// rotation 後舊的 refresh token 仍能 refresh（200），所以拿到新 token 後、存進 Secrets 前當掉也不會登出。
// 這是 Access 目前的行為，不是保證：程式不依賴它。
func (c *Client) refresh(ctx context.Context, stale string) (string, error) {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	s, err := c.load()
	if err != nil {
		return "", err
	}
	if s.AccessToken != stale && s.AccessToken != "" {
		return s.AccessToken, nil
	}
	if s.RefreshToken == "" {
		return "", ErrLoginRequired
	}
	m, err := c.metadata(ctx)
	if err != nil {
		return "", err
	}
	t, err := c.postToken(ctx, m, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {s.RefreshToken},
		"client_id":     {s.ClientID},
		"resource":      {c.cfg.Resource},
	})
	var se *statusError
	if errors.As(err, &se) && (se.status == http.StatusBadRequest || se.status == http.StatusUnauthorized) {
		// Access 拒絕這個 refresh token（invalid_grant）：刪掉 token，留下 client_id，下次登入不用再註冊。
		if err := c.save(session{ClientID: s.ClientID, RedirectURI: s.RedirectURI}); err != nil {
			return "", err
		}
		return "", fmt.Errorf("%w（%v）", ErrLoginRequired, err)
	}
	if err != nil {
		return "", err
	}
	s = t.apply(s)
	if err := c.save(s); err != nil {
		return "", err
	}
	return s.AccessToken, nil
}

func (c *Client) base() http.RoundTripper {
	if c.http.Transport != nil {
		return c.http.Transport
	}
	return http.DefaultTransport
}

func (c *Client) metadata(ctx context.Context) (serverMeta, error) {
	c.mu.Lock()
	cached := c.meta
	c.mu.Unlock()
	if cached != nil {
		return *cached, nil
	}
	var m serverMeta
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.Resource+"/.well-known/oauth-authorization-server", nil)
	if err != nil {
		return m, err
	}
	if err := c.doJSON(req, &m); err != nil {
		return m, fmt.Errorf("auth: discovery：%w", err)
	}
	c.mu.Lock()
	c.meta = &m
	c.mu.Unlock()
	return m, nil
}

func (c *Client) register(ctx context.Context, m serverMeta) (string, error) {
	b, err := json.Marshal(map[string]any{
		"client_name":                c.cfg.ClientName,
		"redirect_uris":              []string{c.cfg.RedirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.RegistrationEndpoint, strings.NewReader(string(b)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := c.doJSON(req, &out); err != nil {
		return "", fmt.Errorf("auth: registration：%w", err)
	}
	if out.ClientID == "" {
		return "", errors.New("auth: registration 沒有回 client_id")
	}
	return out.ClientID, nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

// apply 把新的 token 放進 s。沒有回新的 refresh token 時沿用舊的。
func (t tokenResponse) apply(s session) session {
	s.AccessToken = t.AccessToken
	if t.RefreshToken != "" {
		s.RefreshToken = t.RefreshToken
	}
	s.ExpiresAt = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
	return s
}

// statusError 是 Access 回的非 2xx。
type statusError struct {
	status int
	body   string
}

func (e *statusError) Error() string { return fmt.Sprintf("%d %s", e.status, e.body) }

func (c *Client) postToken(ctx context.Context, m serverMeta, form url.Values) (tokenResponse, error) {
	var t tokenResponse
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := c.doJSON(req, &t); err != nil {
		return t, fmt.Errorf("auth: token：%w", err)
	}
	if t.AccessToken == "" {
		return t, errors.New("auth: token endpoint 沒有回 access_token")
	}
	return t, nil
}

func (c *Client) doJSON(req *http.Request, out any) error {
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return &statusError{status: res.StatusCode, body: trim(body)}
	}
	return json.Unmarshal(body, out)
}

// load 讀登入資料。沒有登入資料時回 ErrLoginRequired。
func (c *Client) load() (session, error) {
	var s session
	err := c.getJSON(sessionKey, &s)
	if errors.Is(err, ErrNoSecret) {
		return s, ErrLoginRequired
	}
	return s, err
}

func (c *Client) save(s session) error { return c.setJSON(sessionKey, s) }

func (c *Client) getJSON(key string, v any) error {
	b, err := c.cfg.Secrets.Get(key)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("auth: %s 的內容壞了：%w", key, err)
	}
	return nil
}

func (c *Client) setJSON(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.cfg.Secrets.Set(key, b)
}

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// trim 截短錯誤訊息裡的回應內容。
func trim(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// deleteSecret 刪除 key。key 本來就不存在不算錯誤。
func (c *Client) deleteSecret(key string) error {
	if err := c.cfg.Secrets.Delete(key); err != nil && !errors.Is(err, ErrNoSecret) {
		return err
	}
	return nil
}
