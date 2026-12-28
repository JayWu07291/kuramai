package cliproto

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const fakeBucket = "kuramai-test"

type fakeR2 struct {
	*httptest.Server
	mu          sync.Mutex
	objects     map[string][]byte
	revoked     bool
	failUploads bool
	onDownload  func()
}

func newFakeR2(t *testing.T) *fakeR2 {
	t.Helper()
	f := &fakeR2{objects: map[string][]byte{}}
	f.Server = httptest.NewServer(f)
	t.Cleanup(f.Close)
	return f
}

func (f *fakeR2) update(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeR2) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/"+fakeBucket+"/")
	body, exists := f.objects[key]
	switch {
	case f.revoked:
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodGet && r.URL.Query().Has("list-type"):
		f.list(w, r)
	case r.Method == http.MethodGet && exists:
		if f.onDownload != nil {
			f.onDownload()
		}
		_, _ = w.Write(body)
	case r.Method == http.MethodGet:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodPut && f.failUploads:
		w.WriteHeader(http.StatusInternalServerError)
	case r.Method == http.MethodPut && exists:
		w.WriteHeader(http.StatusPreconditionFailed)
	case r.Method == http.MethodPut:
		f.objects[key], _ = io.ReadAll(r.Body)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *fakeR2) list(w http.ResponseWriter, r *http.Request) {
	type contents struct {
		Key          string
		LastModified string
		Size         int
	}
	res := struct {
		XMLName  xml.Name `xml:"ListBucketResult"`
		Contents []contents
	}{}
	for key, body := range f.objects {
		if strings.HasPrefix(key, r.URL.Query().Get("prefix")) && key > r.URL.Query().Get("start-after") {
			res.Contents = append(res.Contents, contents{Key: key, LastModified: "2026-11-12T12:30:00.000Z", Size: len(body)})
		}
	}
	slices.SortFunc(res.Contents, func(a, b contents) int { return strings.Compare(a.Key, b.Key) })
	_ = xml.NewEncoder(w).Encode(res)
}

func buildKuramaiWithCredStore(t *testing.T) ExecRunner {
	t.Helper()
	if runtime.GOOS != "windows" {
		replaced, err := filepath.Abs(filepath.Join("..", "sync", "creds_other.go"))
		if err != nil {
			t.Fatal(err)
		}
		plain, err := filepath.Abs(filepath.Join("testdata", "plain_creds.go"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(plain); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(map[string]map[string]string{"Replace": {replaced: plain}})
		if err != nil {
			t.Fatal(err)
		}
		overlay := filepath.Join(t.TempDir(), "overlay.json")
		if err := os.WriteFile(overlay, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GOFLAGS", strings.TrimSpace(os.Getenv("GOFLAGS")+" -overlay="+overlay))
	}
	return buildKuramai(t)
}

func useDataDir(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	dir := filepath.Join(base, "kuramai")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func wantExit(t *testing.T, err error, code Code, exit int) *ErrorDetails {
	t.Helper()
	var cmdErr *Error
	if !errors.As(err, &cmdErr) || cmdErr.Code != code || cmdErr.ExitCode() != exit {
		t.Fatalf("得到 %v，要 %s（exit %d）", err, code, exit)
	}
	return cmdErr.Details
}

func TestClientSyncsThroughTheCompiledExecutable(t *testing.T) {
	runner := buildKuramaiWithCredStore(t)
	ctx := context.Background()
	r2 := newFakeR2(t)
	dir := useDataDir(t)
	lastExit := -1
	client := stubClient(t, RunnerFunc(func(ctx context.Context, req Request) (Response, error) {
		resp, err := runner.Run(ctx, req)
		lastExit = resp.ExitCode
		if len(resp.Stderr) != 0 {
			t.Errorf("run(%v) 的標準錯誤必須空白：%s", req.Args, resp.Stderr)
		}
		return resp, err
	}))
	wantLastExit := func(want int) {
		t.Helper()
		if lastExit != want {
			t.Errorf("子程序 exit code = %d，要 %d", lastExit, want)
		}
	}
	addLocally := func(name string) {
		t.Helper()
		r2.update(func() { r2.failUploads = true })
		if _, err := runner.Run(ctx, Request{Args: []string{
			"categories", "add", "--env", "test", "--category", "food", "--name", name, "--icon", "coffee", "--swatch", "1",
		}}); err != nil {
			t.Fatal(err)
		}
		r2.update(func() { r2.failUploads = false })
	}

	_, err := client.Sync(ctx, ResolveNone)
	wantExit(t, err, CodeSyncNotPaired, ExitError)
	wantLastExit(1)

	resp, err := runner.Run(ctx, Request{Args: []string{
		"init", "--env", "test", "--endpoint", r2.URL, "--bucket", fakeBucket, "--access-key", "a", "--secret-key", "s",
	}})
	if err != nil || resp.ExitCode != 0 {
		t.Fatalf("init = %d %s（%v）", resp.ExitCode, resp.Stderr, err)
	}
	creds, err := os.ReadFile(filepath.Join(dir, "test.creds"))
	if err != nil {
		t.Fatal(err)
	}

	addLocally("咖啡廳")
	synced, err := client.Sync(ctx, ResolveNone)
	if err != nil || synced.Outcome != OutcomeOK || synced.Data.Env != EnvTest || !synced.Data.Uploaded || synced.Data.Seq != 1 || synced.Data.LedgerVersion == 0 {
		t.Fatalf("Sync() = %+v（%v）", synced, err)
	}
	wantLastExit(0)

	list, err := client.SnapshotsList(ctx)
	wantTime := time.Date(2026, 11, 12, 12, 30, 0, 0, time.UTC)
	if err != nil || len(list.Data.Snapshots) != 1 {
		t.Fatalf("SnapshotsList() = %+v（%v）", list, err)
	}
	if s := list.Data.Snapshots[0]; s.Seq != 1 || s.SizeBytes == 0 || s.ObjectKey != "snapshots/0000000001.enc" || !s.LastModified.Equal(wantTime) {
		t.Errorf("快照 = %+v", s)
	}

	restored, err := client.SnapshotsRestore(ctx, SnapshotsRestoreRequest{Seq: 1})
	if want := (SnapshotsRestoreResult{RestoredSeq: 1, Seq: 2, LedgerVersion: synced.Data.LedgerVersion}); err != nil || restored.Data != want {
		t.Errorf("SnapshotsRestore() = %+v（%v），要 %+v", restored, err, want)
	}
	_, err = client.SnapshotsRestore(ctx, SnapshotsRestoreRequest{Seq: 1, RecoveryKey: "bad"})
	wantExit(t, err, CodeCorruptRecoveryKey, ExitUsage)
	wantLastExit(2)

	dbPath := filepath.Join(t.TempDir(), "備份.db")
	backup, err := client.Backup(ctx, dbPath)
	info, statErr := os.Stat(dbPath)
	if err != nil || statErr != nil {
		t.Fatalf("Backup()：%v %v", err, statErr)
	}
	if want := (BackupResult{Path: dbPath, SizeBytes: info.Size(), LedgerVersion: synced.Data.LedgerVersion}); backup.Data != want {
		t.Errorf("Backup() = %+v，要 %+v", backup.Data, want)
	}
	csvPath := filepath.Join(t.TempDir(), "交易.csv")
	export, err := client.ExportCSV(ctx, csvPath)
	if want := (ExportCSVResult{Path: csvPath, LedgerVersion: synced.Data.LedgerVersion}); err != nil || export.Data != want {
		t.Errorf("ExportCSV() = %+v（%v），要 %+v", export, err, want)
	}

	addLocally("甜點店")
	r2.update(func() { r2.objects["snapshots/0000000003.enc"] = []byte("別台裝置的快照") })
	_, err = client.Sync(ctx, ResolveNone)
	diverged := wantExit(t, err, CodeSyncDiverged, ExitDiverged)
	wantLastExit(3)
	if diverged == nil || diverged.Divergence == nil || diverged.Divergence.LocalSeq != 2 || diverged.Divergence.RemoteSeq != 3 {
		t.Errorf("details = %+v", diverged)
	}
	forced, err := client.Sync(ctx, ResolveForcePush)
	if err != nil || !forced.Data.Uploaded || forced.Data.Seq != 4 {
		t.Fatalf("force-push = %+v（%v）", forced, err)
	}

	second := useDataDir(t)
	credsPath := filepath.Join(second, "test.creds")
	if err := os.WriteFile(credsPath, creds, 0o600); err != nil {
		t.Fatal(err)
	}
	r2.update(func() {
		r2.onDownload = func() {
			if err := os.Remove(credsPath); err != nil {
				t.Errorf("移除憑證：%v", err)
			}
		}
	})
	partial, err := client.Sync(ctx, ResolveNone)
	wantLastExit(5)
	want := SyncRunResult{Env: EnvTest, LedgerVersion: forced.Data.LedgerVersion, PullUpdated: true, Seq: 4}
	if err != nil || partial.Outcome != OutcomePartial || partial.Data != want {
		t.Fatalf("partial = %+v（%v），要 %+v", partial, err, want)
	}
	if partial.Error.Code != CodeSyncIncomplete || partial.Sync == nil || partial.Sync.Error == nil || partial.Sync.Error.Code != CodeSyncNotPaired {
		t.Errorf("partial 錯誤 = %+v，sync = %+v", partial.Error, partial.Sync)
	}

	if err := os.WriteFile(credsPath, creds, 0o600); err != nil {
		t.Fatal(err)
	}
	r2.update(func() { r2.onDownload, r2.revoked = nil, true })
	_, err = client.Sync(ctx, ResolveNone)
	wantExit(t, err, CodeSyncAuthFailed, ExitAuthFailed)
	wantLastExit(4)
}
