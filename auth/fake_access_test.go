package auth_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
)

// fakeAccess 是假的 Cloudflare Access：Managed OAuth 的 discovery、registration、authorize、token、revoke，
// 加上 1 個受保護的 API（/api/ping）。行為照 #135 在真的 Access 上看到的：public client 必須帶 PKCE，
// 授權碼交換和 refresh 都回新的 refresh token（rotation），無效的 access token 回 401。
type fakeAccess struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex
	// methods 是 discovery 回報的 PKCE 方法。
	methods []string
	// clients 是 client_id → redirect_uri。
	clients map[string]string
	// codes 是授權碼 → 換 token 需要的值。
	codes map[string]grant
	// access 是有效的 access token；refresh 是有效的 refresh token → client_id。
	access  map[string]bool
	refresh map[string]string
	// refreshFails 讓 refresh 一律回 400 invalid_grant（refresh token 過期）。
	refreshFails bool
	// keepOldRefresh 讓 rotation 後舊的 refresh token 仍有效。
	keepOldRefresh bool
	// registrations、refreshes、tokenRequests 記下呼叫次數。
	registrations, refreshes int
	// apiAuth 是 /api/ping 收到的每個 Authorization header。
	apiAuth []string
	n       int
}

type grant struct {
	clientID, redirect, challenge, method string
}

func newFakeAccess(t *testing.T) *fakeAccess {
	f := &fakeAccess{
		t:       t,
		methods: []string{"S256"},
		clients: map[string]string{},
		codes:   map[string]grant{},
		access:  map[string]bool{},
		refresh: map[string]string{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", f.metadata)
	mux.HandleFunc("POST /cdn-cgi/access/oauth/registration", f.register)
	mux.HandleFunc("GET /cdn-cgi/access/oauth/authorization", f.authorize)
	mux.HandleFunc("POST /cdn-cgi/access/oauth/token", f.token)
	mux.HandleFunc("POST /cdn-cgi/access/oauth/revoke", f.revoke)
	mux.HandleFunc("GET /api/ping", f.ping)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAccess) url() string { return f.srv.URL }

func (f *fakeAccess) next(prefix string) string {
	f.n++
	return fmt.Sprintf("oauth:%s-%d", prefix, f.n)
}

func (f *fakeAccess) metadata(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	base := f.srv.URL + "/cdn-cgi/access/oauth"
	writeJSON(w, 200, map[string]any{
		"issuer":                           f.srv.URL,
		"authorization_endpoint":           base + "/authorization",
		"token_endpoint":                   base + "/token",
		"registration_endpoint":            base + "/registration",
		"revocation_endpoint":              base + "/revoke",
		"code_challenge_methods_supported": f.methods,
	})
}

func (f *fakeAccess) register(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RedirectURIs []string `json:"redirect_uris"`
		AuthMethod   string   `json:"token_endpoint_auth_method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.RedirectURIs) != 1 || body.AuthMethod != "none" {
		writeJSON(w, 400, map[string]string{"error": "invalid_client_metadata"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registrations++
	id := fmt.Sprintf("client-%d", f.registrations)
	f.clients[id] = body.RedirectURIs[0]
	writeJSON(w, 201, map[string]any{"client_id": id, "redirect_uris": body.RedirectURIs})
}

// authorize 當作使用者已在瀏覽器登入：直接 302 回 redirect_uri，帶授權碼和原本的 state。
func (f *fakeAccess) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	defer f.mu.Unlock()
	redirect, ok := f.clients[q.Get("client_id")]
	if !ok || redirect != q.Get("redirect_uri") || q.Get("response_type") != "code" {
		http.Error(w, "bad client", 400)
		return
	}
	back := url.Values{"state": {q.Get("state")}}
	if q.Get("code_challenge") == "" {
		back.Set("error", "invalid_request")
		back.Set("error_description", "code_challenge is required for public clients")
	} else {
		code := f.next("code")
		f.codes[code] = grant{clientID: q.Get("client_id"), redirect: redirect, challenge: q.Get("code_challenge"), method: q.Get("code_challenge_method")}
		back.Set("code", code)
	}
	http.Redirect(w, r, redirect+"?"+back.Encode(), http.StatusFound)
}

func (f *fakeAccess) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid_request"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		g, ok := f.codes[r.PostForm.Get("code")]
		delete(f.codes, r.PostForm.Get("code"))
		if !ok || g.clientID != r.PostForm.Get("client_id") || g.redirect != r.PostForm.Get("redirect_uri") {
			writeJSON(w, 400, map[string]string{"error": "invalid_grant"})
			return
		}
		// 假的 Access 只接受 S256：verifier 的 SHA-256 必須等於 challenge。
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if g.method != "S256" || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
			writeJSON(w, 400, map[string]string{"error": "invalid_grant", "error_description": "PKCE verification failed"})
			return
		}
		f.issue(w, g.clientID)
	case "refresh_token":
		f.refreshes++
		old := r.PostForm.Get("refresh_token")
		id, ok := f.refresh[old]
		if f.refreshFails || !ok || id != r.PostForm.Get("client_id") {
			writeJSON(w, 400, map[string]string{"error": "invalid_grant", "error_description": "Invalid refresh token"})
			return
		}
		if !f.keepOldRefresh {
			delete(f.refresh, old)
		}
		f.issue(w, id)
	default:
		writeJSON(w, 400, map[string]string{"error": "unsupported_grant_type"})
	}
}

// issue 發新的 access token 和新的 refresh token。呼叫時已持有 f.mu。
func (f *fakeAccess) issue(w http.ResponseWriter, clientID string) {
	a, rt := f.next("access"), f.next("refresh")
	f.access[a] = true
	f.refresh[rt] = clientID
	writeJSON(w, 200, map[string]any{"access_token": a, "refresh_token": rt, "token_type": "bearer", "expires_in": 600})
}

func (f *fakeAccess) revoke(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.refresh, r.PostForm.Get("token"))
	w.WriteHeader(200)
}

func (f *fakeAccess) ping(w http.ResponseWriter, r *http.Request) {
	h := r.Header.Get("Authorization")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apiAuth = append(f.apiAuth, h)
	if !f.access[strings.TrimPrefix(h, "Bearer ")] {
		w.Header().Set("WWW-Authenticate", `Bearer realm="OAuth", error="invalid_token"`)
		writeJSON(w, 401, map[string]string{"error": "invalid_token"})
		return
	}
	writeJSON(w, 200, map[string]string{"ok": "pong"})
}

// expireAccess 讓目前全部的 access token 失效，像 10 分鐘過後。
func (f *fakeAccess) expireAccess() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.access)
}

func (f *fakeAccess) refreshCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refreshes
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// memSecrets 是記憶體中的 auth.Secrets。同一個 memSecrets 給 2 個 auth.Client，就像關掉 APP 再打開。
type memSecrets struct{ m map[string][]byte }

func newSecrets() *memSecrets { return &memSecrets{m: map[string][]byte{}} }

func (s *memSecrets) Get(key string) ([]byte, error) {
	v, ok := s.m[key]
	if !ok {
		return nil, auth.ErrNoSecret
	}
	return v, nil
}

func (s *memSecrets) Set(key string, v []byte) error {
	s.m[key] = append([]byte(nil), v...)
	return nil
}

func (s *memSecrets) Delete(key string) error {
	if _, ok := s.m[key]; !ok {
		return auth.ErrNoSecret
	}
	delete(s.m, key)
	return nil
}

// browser 是假的 Safari：記下打開的網址。visit 照著網址走到 Access，回傳 Access 轉回 APP 的回呼網址。
type browser struct {
	t      *testing.T
	opened []string
}

func (b *browser) open(u string) error {
	b.opened = append(b.opened, u)
	return nil
}

func (b *browser) last() string {
	b.t.Helper()
	if len(b.opened) == 0 {
		b.t.Fatal("沒有打開瀏覽器")
	}
	return b.opened[len(b.opened)-1]
}

func (b *browser) visit() string {
	b.t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(b.last())
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusFound {
		b.t.Fatalf("authorize 回 %d", res.StatusCode)
	}
	return res.Header.Get("Location")
}

const redirect = "kuramai-test://oauth/callback"

func newClient(f *fakeAccess, s auth.Secrets, b *browser) *auth.Client {
	return auth.New(auth.Config{
		Resource:    f.url(),
		RedirectURI: redirect,
		ClientName:  "kuramai test",
		Secrets:     s,
		OpenBrowser: b.open,
	})
}

func ping(t *testing.T, c *auth.Client, f *fakeAccess) (int, error) {
	t.Helper()
	res, err := c.HTTPClient().Get(f.url() + "/api/ping")
	if err != nil {
		return 0, err
	}
	_ = res.Body.Close()
	return res.StatusCode, nil
}

// loggedIn 走完整個登入流程，回傳已登入的 Client。
func loggedIn(t *testing.T, f *fakeAccess, s auth.Secrets) *auth.Client {
	t.Helper()
	b := &browser{t: t}
	c := newClient(f, s, b)
	if err := c.Login(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := c.HandleCallback(t.Context(), b.visit()); err != nil {
		t.Fatal(err)
	}
	return c
}

// rejectAll 讓 /api/ping 一律回 401，其他路徑照常。
func rejectAll(f *fakeAccess) http.Handler {
	next := f.srv.Config.Handler
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/ping" {
			f.mu.Lock()
			f.apiAuth = append(f.apiAuth, r.Header.Get("Authorization"))
			f.mu.Unlock()
			writeJSON(w, 401, map[string]string{"error": "invalid_token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// tokenDown 讓 token endpoint 回 503，像 Access 暫時故障。refresh 仍算 1 次。
func tokenDown(f *fakeAccess) http.Handler {
	next := f.srv.Config.Handler
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}
