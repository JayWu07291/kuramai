package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/ledger"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

func testDeps(t *testing.T, dir string, creds kuramaisync.CredStore) (deps, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	return deps{
		stdout:    &stdout,
		stderr:    &stderr,
		dataDir:   func() (string, error) { return dir, nil },
		credStore: func(string) (kuramaisync.CredStore, error) { return creds, nil },
		s3Factory: kuramaisync.NewS3Client,
		now:       func() time.Time { return time.Date(2026, 11, 12, 12, 0, 0, 0, time.FixedZone("Asia/Taipei", 8*60*60)) },
		rand:      rand.Reader,
	}, &stdout, &stderr
}

func setupTestR2(t *testing.T) (*r2fake.Server, kuramaisync.CredStore, string, []byte) {
	t.Helper()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	keyID, key, err := kuramaisync.NewSnapshotKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	creds := kuramaisync.NewMemoryCredStore()
	if err := creds.Save(kuramaisync.Credentials{
		Env: "test", Endpoint: srv.URL, Bucket: srv.Bucket,
		AccessKeyID: "test-access", SecretAccessKey: "test-secret",
		KeyID: keyID, Key: key,
	}); err != nil {
		t.Fatal(err)
	}
	return srv, creds, keyID, key
}

type failingPutClient struct {
	kuramaisync.S3Client
	failPut bool
}

func (c *failingPutClient) PutObjectIfNoneMatch(ctx context.Context, key string, body []byte) error {
	if c.failPut {
		return errors.New("simulated upload failure")
	}
	return c.S3Client.PutObjectIfNoneMatch(ctx, key, body)
}

func TestSeedRejectsProdAndMissingEnv(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"prod rejected", []string{"--env", "prod"}},
		{"missing env rejected", []string{}},
		{"unknown env rejected", []string{"--env", "staging"}},
		{"bad today rejected", []string{"--env", "local", "--today", "not-a-date"}},
		{"unknown flag rejected", []string{"--env", "local", "--bogus"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, _, stderr := testDeps(t, t.TempDir(), kuramaisync.NewMemoryCredStore())
			if code := execute(context.Background(), tc.args, d); code != exitUsage {
				t.Errorf("execute(%v) = %d, want %d (stderr=%s)", tc.args, code, exitUsage, stderr.String())
			}
		})
	}
}

func TestSeedLocalWritesRealSQLiteWithoutTouchingR2(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "custom.db")
	d, stdout, stderr := testDeps(t, dir, kuramaisync.NewMemoryCredStore())
	code := execute(context.Background(), []string{"--env", "local", "--out", out, "--today", "2026-11-12"}, d)
	if code != exitOK {
		t.Fatalf("execute local = %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "種子資料") {
		t.Errorf("stdout 缺少摘要：%q", stdout.String())
	}
	defaults := rules.DefaultSettings()
	store, err := ledger.Open(context.Background(), out, ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	n, err := store.LiveTxCount(context.Background())
	if err != nil || n < 800 {
		t.Errorf("LiveTxCount = %d (%v), want >= 800", n, err)
	}
}

func TestSeedTestClearsFakeR2AndUploadsFreshSnapshot(t *testing.T) {
	dir := t.TempDir()
	srv, creds, keyID, key := setupTestR2(t)
	srv.Put("snapshots/0000000001.enc", r2fake.Object{Body: []byte("stale-1"), LastModified: time.Now()})
	srv.Put("snapshots/0000000002.enc", r2fake.Object{Body: []byte("stale-2"), LastModified: time.Now()})

	d, _, stderr := testDeps(t, dir, creds)
	code := execute(context.Background(), []string{"--env", "test", "--today", "2026-11-12"}, d)
	if code != exitOK {
		t.Fatalf("execute test = %d, stderr=%s", code, stderr.String())
	}

	keys := srv.Keys()
	if len(keys) != 1 || keys[0] != "snapshots/0000000003.enc" {
		t.Fatalf("測試 R2 快照鍵 = %v, want [snapshots/0000000003.enc]", keys)
	}
	obj, ok := srv.Get("snapshots/0000000003.enc")
	if !ok {
		t.Fatal("缺少 snapshots/0000000003.enc")
	}
	raw, _, err := kuramaisync.OpenSnapshot(obj.Body, map[string][]byte{keyID: key})
	if err != nil {
		t.Fatalf("新上傳的快照解不開：%v", err)
	}
	defaults := rules.DefaultSettings()
	verifyStore, err := ledger.Open(context.Background(), filepath.Join(t.TempDir(), "verify.db"), ledger.OpenOptions{Defaults: &defaults})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = verifyStore.Close() }()
	_, txCount, err := verifyStore.InspectBytes(context.Background(), raw, ledger.CurrentUserVersion)
	if err != nil || txCount < 800 {
		t.Errorf("快照檢驗 txCount=%d (%v), want >= 800", txCount, err)
	}
}

func TestSeedTestEmptyBucketUploadsSeqOne(t *testing.T) {
	dir := t.TempDir()
	srv, creds, _, _ := setupTestR2(t)

	d, _, stderr := testDeps(t, dir, creds)
	if code := execute(context.Background(), []string{"--env", "test", "--today", "2026-11-12"}, d); code != exitOK {
		t.Fatalf("execute test = %d, stderr=%s", code, stderr.String())
	}
	keys := srv.Keys()
	if len(keys) != 1 || keys[0] != "snapshots/0000000001.enc" {
		t.Fatalf("空 bucket 上傳快照鍵 = %v, want [snapshots/0000000001.enc]", keys)
	}
}

func TestSeedTestUploadFailureKeepsOldSnapshotsAndRetryAdvancesSeq(t *testing.T) {
	dir := t.TempDir()
	srv, creds, _, _ := setupTestR2(t)
	srv.Put("snapshots/0000000004.enc", r2fake.Object{Body: []byte("stale-4"), LastModified: time.Now()})
	srv.Put("snapshots/0000000005.enc", r2fake.Object{Body: []byte("stale-5"), LastModified: time.Now()})

	failPut := true
	d, _, stderr := testDeps(t, dir, creds)
	d.s3Factory = func(cfg kuramaisync.S3Config) kuramaisync.S3Client {
		return &failingPutClient{S3Client: kuramaisync.NewS3Client(cfg), failPut: failPut}
	}

	if code := execute(context.Background(), []string{"--env", "test", "--today", "2026-11-12"}, d); code != exitErr {
		t.Fatalf("上傳失敗應回傳 exitErr，實際 %d", code)
	}
	if got := srv.Keys(); len(got) != 2 {
		t.Fatalf("上傳失敗後不應先刪除舊快照，現存 %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "test.sync_state.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("上傳失敗後不應寫入同步狀態檔：%v", err)
	}

	failPut = false
	stderr.Reset()
	if code := execute(context.Background(), []string{"--env", "test", "--today", "2026-11-12"}, d); code != exitOK {
		t.Fatalf("重試上傳失敗 %d，stderr=%s", code, stderr.String())
	}
	if got := srv.Keys(); len(got) != 1 || got[0] != "snapshots/0000000006.enc" {
		t.Fatalf("重試後應保留 seq=6 並清除舊快照，實際 %v", got)
	}
}

func TestSeedTestRejectsOverflowingSnapshotSeq(t *testing.T) {
	dir := t.TempDir()
	srv, creds, _, _ := setupTestR2(t)
	srv.Put("snapshots/9999999999.enc", r2fake.Object{Body: []byte("max-seq"), LastModified: time.Now()})

	d, _, stderr := testDeps(t, dir, creds)
	if code := execute(context.Background(), []string{"--env", "test", "--today", "2026-11-12"}, d); code != exitErr {
		t.Fatalf("超過 10 位數序號應回傳 exitErr，實際 %d（stderr=%s）", code, stderr.String())
	}
	if got := srv.Keys(); len(got) != 1 || got[0] != "snapshots/9999999999.enc" {
		t.Fatalf("序號超限時不得刪除既有快照，現存 %v", got)
	}
}
