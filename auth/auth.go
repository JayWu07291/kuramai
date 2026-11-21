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
	ErrNoSecret      = errors.New("auth: secret not found")
	ErrLoginRequired = errors.New("auth: login required")
	ErrStateMismatch = errors.New("auth: callback state mismatch")
)

type Secrets interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

type Config struct {
	Resource    string
	RedirectURI string
	ClientName  string
	Secrets     Secrets
	OpenBrowser func(url string) error
	HTTP        *http.Client
}

const (
	sessionKey = "auth-session"
	pendingKey = "auth-pending"
)

type session struct {
	ClientID     string    `json:"client_id"`
	RedirectURI  string    `json:"redirect_uri"`
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitzero"`
}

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

type Client struct {
	cfg  Config
	http *http.Client

	mu        sync.Mutex
	meta      *serverMeta
	refreshMu sync.Mutex
}

func New(cfg Config) *Client {
	h := cfg.HTTP
	if h == nil {
		h = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{cfg: cfg, http: h}
}

func (c *Client) LoggedIn() bool {
	s, err := c.load()
	return err == nil && s.RefreshToken != ""
}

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

func (t tokenResponse) apply(s session) session {
	s.AccessToken = t.AccessToken
	if t.RefreshToken != "" {
		s.RefreshToken = t.RefreshToken
	}
	s.ExpiresAt = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
	return s
}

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

func trim(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

func (c *Client) deleteSecret(key string) error {
	if err := c.cfg.Secrets.Delete(key); err != nil && !errors.Is(err, ErrNoSecret) {
		return err
	}
	return nil
}
