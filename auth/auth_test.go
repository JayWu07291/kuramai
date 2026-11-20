package auth_test

import (
	"errors"
	"net/url"
	"testing"

	"github.com/JayWu07291/kuramai/auth"
)

func TestAfterLoginRequestsCarryTheAccessToken(t *testing.T) {
	f := newFakeAccess(t)
	c := loggedIn(t, f, newSecrets())

	status, err := ping(t, c, f)
	if err != nil || status != 200 {
		t.Fatalf("ping → %d %v", status, err)
	}
	if got := f.apiAuth[0]; got != "Bearer oauth:access-2" {
		t.Errorf("Authorization %q", got)
	}
}

func TestCallbackWithAnotherStateIsRejectedWithoutTokenExchange(t *testing.T) {
	f := newFakeAccess(t)
	b := &browser{t: t}
	c := newClient(f, newSecrets(), b)
	if err := c.Login(t.Context()); err != nil {
		t.Fatal(err)
	}
	back, _ := url.Parse(b.visit())
	q := back.Query()
	q.Set("state", "forged")
	back.RawQuery = q.Encode()

	if err := c.HandleCallback(t.Context(), back.String()); !errors.Is(err, auth.ErrStateMismatch) {
		t.Fatalf("err %v", err)
	}
	if c.LoggedIn() {
		t.Error("state 不符的回呼讓 APP 變成已登入")
	}
}

func TestCallbackWithoutLoginInProgressIsRejected(t *testing.T) {
	f := newFakeAccess(t)
	c := newClient(f, newSecrets(), &browser{t: t})
	err := c.HandleCallback(t.Context(), redirect+"?code=oauth:code-1&state=abc")
	if !errors.Is(err, auth.ErrStateMismatch) {
		t.Fatalf("err %v", err)
	}
}

func TestLoginSendsOnlyS256CodeChallenge(t *testing.T) {
	f := newFakeAccess(t)
	b := &browser{t: t}
	c := newClient(f, newSecrets(), b)
	if err := c.Login(t.Context()); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(b.last())
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" {
		t.Errorf("code_challenge_method %q", q.Get("code_challenge_method"))
	}
	// 43 字元是 SHA-256 的 base64url（沒有 padding）。
	if len(q.Get("code_challenge")) != 43 {
		t.Errorf("code_challenge %q", q.Get("code_challenge"))
	}
	// 假的 Access 只在 verifier 的 SHA-256 等於 challenge 時發 token。
	if err := c.HandleCallback(t.Context(), b.visit()); err != nil {
		t.Fatal(err)
	}
}

func TestLoginRefusesAccessWithoutS256(t *testing.T) {
	f := newFakeAccess(t)
	f.methods = []string{"plain"}
	b := &browser{t: t}
	c := newClient(f, newSecrets(), b)
	if err := c.Login(t.Context()); err == nil {
		t.Fatal("Access 不支援 S256 時仍開始登入")
	}
	if len(b.opened) != 0 {
		t.Errorf("打開了瀏覽器：%q", b.opened)
	}
}

func TestAfter401TheClientRefreshesOnceAndResends(t *testing.T) {
	f := newFakeAccess(t)
	c := loggedIn(t, f, newSecrets())
	f.expireAccess()

	status, err := ping(t, c, f)
	if err != nil || status != 200 {
		t.Fatalf("ping → %d %v", status, err)
	}
	if f.refreshCount() != 1 {
		t.Errorf("refresh %d 次", f.refreshCount())
	}
	if len(f.apiAuth) != 2 || f.apiAuth[0] == f.apiAuth[1] {
		t.Errorf("API 收到 %q：重送必須帶新的 access token", f.apiAuth)
	}
}

func TestA401AfterTheRefreshIsReturnedWithoutAnotherRefresh(t *testing.T) {
	f := newFakeAccess(t)
	c := loggedIn(t, f, newSecrets())
	f.expireAccess()
	// 假的 API 收到第 2 個請求前，也讓剛發的 access token 失效。
	f.srv.Config.Handler = rejectAll(f)

	status, err := ping(t, c, f)
	if err != nil || status != 401 {
		t.Fatalf("ping → %d %v", status, err)
	}
	if f.refreshCount() != 1 {
		t.Errorf("refresh %d 次，只能 1 次", f.refreshCount())
	}
}

func TestRotatedRefreshTokenIsKeptForTheNextRefresh(t *testing.T) {
	f := newFakeAccess(t)
	s := newSecrets()
	c := loggedIn(t, f, s)
	for i := range 2 {
		f.expireAccess()
		if status, err := ping(t, c, f); err != nil || status != 200 {
			t.Fatalf("第 %d 次 ping → %d %v", i+1, status, err)
		}
	}
	// 重開 APP 後，用存下的新 refresh token 仍能更新。
	f.expireAccess()
	if status, err := ping(t, newClient(f, s, &browser{t: t}), f); err != nil || status != 200 {
		t.Fatalf("重開後 ping → %d %v", status, err)
	}
}

func TestRejectedRefreshReportsLoginRequired(t *testing.T) {
	f := newFakeAccess(t)
	c := loggedIn(t, f, newSecrets())
	f.expireAccess()
	f.refreshFails = true

	if _, err := ping(t, c, f); !errors.Is(err, auth.ErrLoginRequired) {
		t.Fatalf("err %v", err)
	}
	if c.LoggedIn() {
		t.Error("refresh 被拒後仍是已登入")
	}
}

func TestRefreshThatCannotReachAccessKeepsTheLogin(t *testing.T) {
	f := newFakeAccess(t)
	c := loggedIn(t, f, newSecrets())
	f.expireAccess()
	f.srv.Config.Handler = tokenDown(f)

	_, err := ping(t, c, f)
	if err == nil || errors.Is(err, auth.ErrLoginRequired) {
		t.Fatalf("err %v：Access 暫時無法連線不是需要重新登入", err)
	}
	if !c.LoggedIn() {
		t.Error("Access 暫時無法連線就刪掉了登入資料")
	}
}

func TestReopenedAppIsStillLoggedIn(t *testing.T) {
	f := newFakeAccess(t)
	s := newSecrets()
	loggedIn(t, f, s)

	reopened := newClient(f, s, &browser{t: t})
	if !reopened.LoggedIn() {
		t.Fatal("重開後不是已登入")
	}
	if status, err := ping(t, reopened, f); err != nil || status != 200 {
		t.Fatalf("ping → %d %v", status, err)
	}
}

func TestLogoutDeletesTheLoginAndRevokesTheRefreshToken(t *testing.T) {
	f := newFakeAccess(t)
	s := newSecrets()
	c := loggedIn(t, f, s)

	if err := c.Logout(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.LoggedIn() || len(s.m) != 0 {
		t.Errorf("登出後 Secrets 仍有 %d 個 key", len(s.m))
	}
	if _, err := ping(t, c, f); !errors.Is(err, auth.ErrLoginRequired) {
		t.Errorf("登出後 ping 的 err %v", err)
	}
	if len(f.refresh) != 0 {
		t.Errorf("Access 仍接受 %d 個 refresh token", len(f.refresh))
	}
}

func TestLogoutWithoutReachingAccessStillDeletesTheLogin(t *testing.T) {
	f := newFakeAccess(t)
	s := newSecrets()
	c := loggedIn(t, f, s)
	f.srv.Close()

	if err := c.Logout(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.LoggedIn() {
		t.Error("連不到 Access 時沒有登出")
	}
}
