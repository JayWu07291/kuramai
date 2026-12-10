package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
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
	srv := newFakeR2(t)
	srv.PageSize = 2
	for i := 1; i <= 5; i++ {
		srv.Put(fmt.Sprintf("snapshots/%010d.enc", i), r2fake.Object{Body: bytes.Repeat([]byte("x"), i), LastModified: t0.Add(time.Duration(i) * time.Hour)})
	}
	srv.Put("other/file", r2fake.Object{Body: []byte("x"), LastModified: t0})
	got, err := clientFor(srv, "test-access").ListObjectsV2(bg, "snapshots/")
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

func TestDeleteRemovesTheObjectAndMissingObjectsReportNotFound(t *testing.T) {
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

func TestARevokedTokenReportsAuthFailedOnEveryOperation(t *testing.T) {
	srv := newFakeR2(t)
	c := clientFor(srv, "revoked-access")
	_, listErr := c.ListObjectsV2(bg, "snapshots/")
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
