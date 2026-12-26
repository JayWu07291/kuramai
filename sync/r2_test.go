package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/sync/r2fake"
)

var bg = context.Background()

var t0 = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func newFakeR2(t *testing.T) *r2fake.Server {
	t.Helper()
	srv := r2fake.New("ledger-test", "test-access", func() time.Time { return t0 })
	t.Cleanup(srv.Close)
	return srv
}

func clientFor(srv *r2fake.Server, accessKeyID string) S3Client {
	return NewS3Client(S3Config{Endpoint: srv.URL, Bucket: srv.Bucket, AccessKeyID: accessKeyID, SecretAccessKey: "test-secret", Now: func() time.Time { return t0 }})
}

func TestPutObjectUsesAPathStyleURLAndRefusesToOverwrite(t *testing.T) {
	t.Parallel()
	srv := newFakeR2(t)
	c := clientFor(srv, "test-access")
	if err := c.PutObjectIfNoneMatch(bg, "snapshots/0000000001.enc", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if got := srv.Requests()[0]; got != "PUT /ledger-test/snapshots/0000000001.enc" {
		t.Errorf("請求是 %q，要 path-style /ledger-test/snapshots/0000000001.enc", got)
	}
	for _, status := range []int{http.StatusPreconditionFailed, http.StatusConflict} {
		srv.SetConflictStatus(status)
		if err := c.PutObjectIfNoneMatch(bg, "snapshots/0000000001.enc", []byte("two")); !errors.Is(err, ErrPreconditionFailed) {
			t.Errorf("HTTP %d 得到 %v，要 ErrPreconditionFailed", status, err)
		}
	}
	got, err := c.GetObject(bg, "snapshots/0000000001.enc")
	if err != nil || string(got) != "one" {
		t.Errorf("讀回 %q（%v），要 one", got, err)
	}
}

func TestListObjectsV2FollowsEveryPage(t *testing.T) {
	t.Parallel()
	srv := newFakeR2(t)
	srv.PageSize = 2
	for i := 1; i <= 5; i++ {
		srv.Put(fmt.Sprintf("snapshots/%010d.enc", i), r2fake.Object{Body: bytes.Repeat([]byte("x"), i), LastModified: t0.Add(time.Duration(i) * time.Hour)})
	}
	srv.Put("other/file", r2fake.Object{Body: []byte("x"), LastModified: t0})
	got, err := clientFor(srv, "test-access").ListObjectsV2(bg, "snapshots/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("列出 %d 個物件，要 5 個", len(got))
	}
	last := got[4]
	if last.Key != "snapshots/0000000005.enc" || last.Size != 5 || !last.LastModified.Equal(t0.Add(5*time.Hour)) {
		t.Errorf("最後一個物件是 %+v", last)
	}
	if n := len(srv.Requests()); n != 3 {
		t.Errorf("發出 %d 次請求，要 3 頁", n)
	}
}

func TestListObjectsV2SkipsKeysUpToStartAfterAcrossPages(t *testing.T) {
	t.Parallel()
	srv := newFakeR2(t)
	srv.PageSize = 2
	for i := 1; i <= 7; i++ {
		srv.Put(fmt.Sprintf("snapshots/%010d.enc", i), r2fake.Object{Body: []byte("x"), LastModified: t0.Add(time.Duration(i) * time.Hour)})
	}
	srv.Put("other/file", r2fake.Object{Body: []byte("x"), LastModified: t0})
	got, err := clientFor(srv, "test-access").ListObjectsV2(bg, "snapshots/", "snapshots/0000000002.enc")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("列出 %d 個物件（%+v），要 5 個（0000000003–0000000007）", len(got), got)
	}
	for i, wantSeq := range []int{3, 4, 5, 6, 7} {
		wantKey := fmt.Sprintf("snapshots/%010d.enc", wantSeq)
		if got[i].Key != wantKey {
			t.Errorf("got[%d].Key = %q，要 %q", i, got[i].Key, wantKey)
		}
	}
	reqs := srv.Requests()
	if len(reqs) != 3 {
		t.Fatalf("發出 %d 次請求（%v），要 3 頁", len(reqs), reqs)
	}
	if !bytes.Contains([]byte(reqs[0]), []byte("start-after=snapshots%2F0000000002.enc")) {
		t.Errorf("第 1 頁請求缺少 start-after：%s", reqs[0])
	}
	for i := 1; i < len(reqs); i++ {
		if bytes.Contains([]byte(reqs[i]), []byte("start-after=")) {
			t.Errorf("第 %d 頁 continuation 請求不應帶 start-after：%s", i+1, reqs[i])
		}
	}
}

func TestDeleteRemovesTheObjectAndMissingObjectsReportNotFound(t *testing.T) {
	t.Parallel()
	srv := newFakeR2(t)
	c := clientFor(srv, "test-access")
	srv.Put("snapshots/0000000001.enc", r2fake.Object{Body: []byte("x"), LastModified: t0})
	if err := c.DeleteObject(bg, "snapshots/0000000001.enc"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetObject(bg, "snapshots/0000000001.enc"); !errors.Is(err, ErrObjectNotFound) {
		t.Errorf("刪掉後讀取得到 %v，要 ErrObjectNotFound", err)
	}
}

func TestNewS3ClientUsesDefaultTimeoutClient(t *testing.T) {
	t.Parallel()
	c := NewS3Client(S3Config{Endpoint: "http://127.0.0.1:0", Bucket: "b", AccessKeyID: "a", SecretAccessKey: "s"})
	s3 := c.(*s3Client)
	if s3.cfg.HTTP == nil || s3.cfg.HTTP == http.DefaultClient {
		t.Fatalf("預設 HTTP client 不得為 nil 或 http.DefaultClient")
	}
	if s3.cfg.HTTP.Timeout != DefaultHTTPTimeout {
		t.Fatalf("預設 HTTP client 逾時是 %v，要 %v", s3.cfg.HTTP.Timeout, DefaultHTTPTimeout)
	}
}

func TestS3ClientTimesOutOnUnresponsiveEndpoint(t *testing.T) {
	t.Parallel()
	hung := r2fake.NewUnresponsiveServer()
	t.Cleanup(hung.Close)
	c := NewS3Client(S3Config{
		Endpoint:        hung.URL,
		Bucket:          "ledger-test",
		AccessKeyID:     "test-access",
		SecretAccessKey: "test-secret",
		Timeout:         50 * time.Millisecond,
		Now:             func() time.Time { return t0 },
	})
	ctx, cancel := context.WithTimeout(bg, 2*time.Second)
	defer cancel()
	start := time.Now()
	_, err := c.GetObject(ctx, "snapshots/0000000001.enc")
	if err == nil {
		t.Fatal("無回應端點應在逾時後回傳錯誤")
	}
	if ctx.Err() != nil {
		t.Fatalf("應由 S3 HTTP 客戶端逾時，不是呼叫端 context 取消：%v", ctx.Err())
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("錯誤是 %v，要包含 context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Errorf("無回應端點耗時 %v，應在 1s 內逾時", elapsed)
	}
}

func TestARevokedTokenReportsAuthFailedOnEveryOperation(t *testing.T) {
	t.Parallel()
	srv := newFakeR2(t)
	c := clientFor(srv, "revoked-access")
	_, listErr := c.ListObjectsV2(bg, "snapshots/", "")
	_, getErr := c.GetObject(bg, "k")
	for name, err := range map[string]error{
		"put":    c.PutObjectIfNoneMatch(bg, "k", nil),
		"get":    getErr,
		"list":   listErr,
		"delete": c.DeleteObject(bg, "k"),
	} {
		if !errors.Is(err, ErrAuthFailed) {
			t.Errorf("%s 得到 %v，要 ErrAuthFailed", name, err)
		}
	}
}

func TestAnUnexpectedStatusIsReportedWithItsCodeAndMessage(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Bad Gateway", http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	c := NewS3Client(S3Config{Endpoint: srv.URL, Bucket: "b", AccessKeyID: "a", SecretAccessKey: "s"})
	err := c.PutObjectIfNoneMatch(bg, "snapshots/0000000001.enc", nil)
	var status HTTPStatusError
	if !errors.As(err, &status) || status.Status != http.StatusBadGateway {
		t.Errorf("HTTP 502 得到 %#v，要帶狀態碼 502 的 HTTPStatusError", err)
	}
	if want := "PutObject snapshots/0000000001.enc：HTTP 502 Bad Gateway"; err == nil || err.Error() != want {
		t.Errorf("錯誤文字是 %v，要 %q", err, want)
	}
}
