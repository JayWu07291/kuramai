package cliproto

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func startBucket(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	putStatus := &atomic.Int64{}
	putStatus.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.Method == http.MethodPut {
			w.WriteHeader(int(putStatus.Load()))
			return
		}
		_, _ = io.WriteString(w, "<ListBucketResult></ListBucketResult>")
	}))
	t.Cleanup(srv.Close)
	return srv, putStatus
}

func wantCommandError(t *testing.T, err error, code Code) {
	t.Helper()
	var cmdErr *Error
	if !errors.As(err, &cmdErr) || cmdErr.Code != code {
		t.Errorf("得到 %v，要 %s", err, code)
	}
}

func TestClientQueriesAndAddsSubcategoriesThroughTheCompiledExecutable(t *testing.T) {
	t.Parallel()
	baseRunner := buildKuramaiWithCredStore(t, nil)
	ctx := context.Background()
	bento := SubcategoryAddRequest{Category: "飲食", Name: "便當「大」", Icon: "utensils", Swatch: 1}

	t.Run("本機查詢與寫入", func(t *testing.T) {
		t.Parallel()
		runner := newScopedRunner(baseRunner)
		dataDir := runner.useDataDir(t)
		client := stubClient(t, runner)
		added, err := client.SubcategoryAdd(ctx, bento, WriteOptions{})
		if err != nil || added.Outcome != OutcomeOK || added.Sync != nil || added.Data.LedgerVersion != 1 || added.Data.Subcategory.Name != bento.Name {
			t.Fatalf("SubcategoryAdd() = %+v（%v）", added, err)
		}
		cats, err := client.CategoryList(ctx, CategoryListRequest{})
		if err != nil || cats.Data.LedgerVersion != 1 {
			t.Fatalf("CategoryList() = %+v（%v）", cats, err)
		}
		food := cats.Data.Categories[0].Subcategories
		if last := food[len(food)-1]; last != *added.Data.Subcategory {
			t.Errorf("清單最後一筆 = %+v，要 %+v", last, added.Data.Subcategory)
		}
		txs, err := client.TxList(ctx, TxListRequest{Month: "2026-11", Limit: 3})
		if err != nil || txs.Data.LedgerVersion != 1 || len(txs.Data.Transactions) != 0 {
			t.Errorf("TxList() = %+v（%v）", txs, err)
		}

		if err := os.WriteFile(filepath.Join(dataDir, "test.sync_state.json"), []byte("{壞"), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := client.Status(ctx, StatusRequest{})
		if err != nil || st.Outcome != OutcomeOK || st.Data.LedgerVersion != 1 || st.Data.PendingChanges != nil ||
			st.Data.SyncStatus != SyncStatusUnknown || st.Data.SyncError == nil || st.Data.SyncError.Code != CodeSyncStateUnknown {
			t.Errorf("Status() = %+v（%v）", st, err)
		}
	})

	t.Run("錯誤碼", func(t *testing.T) {
		t.Parallel()
		runner := newScopedRunner(baseRunner)
		runner.useDataDir(t)
		client := stubClient(t, runner)
		stale := int64(9)
		_, err := client.SubcategoryAdd(ctx, bento, WriteOptions{ExpectedVersion: &stale})
		wantCommandError(t, err, CodeVersionConflict)
		_, err = client.SubcategoryAdd(ctx, bento, WriteOptions{Sync: true})
		wantCommandError(t, err, CodeSyncNotPaired)
		_, err = client.SubcategoryAdd(ctx, SubcategoryAddRequest{Category: "food", Name: "便當", Icon: "bogus", Swatch: 1}, WriteOptions{})
		wantCommandError(t, err, CodeInvalidIcon)
		_, err = client.TxList(ctx, TxListRequest{Month: "bad"})
		wantCommandError(t, err, CodeUsage)
	})

	t.Run("同步與部分完成", func(t *testing.T) {
		t.Parallel()
		runner := newScopedRunner(baseRunner)
		runner.useDataDir(t)
		client := stubClient(t, runner)
		srv, putStatus := startBucket(t)
		resp, err := runner.Run(ctx, Request{Args: []string{"init", "--env", "test", "--endpoint", srv.URL, "--bucket", "b", "--access-key", "a", "--secret-key", "s"}})
		if err != nil || resp.ExitCode != 0 {
			t.Fatalf("init = %d %s（%v）", resp.ExitCode, resp.Stderr, err)
		}
		putStatus.Store(http.StatusForbidden)
		partial, err := client.SubcategoryAdd(ctx, bento, WriteOptions{Sync: true})
		if err != nil || partial.Outcome != OutcomePartial || partial.Data.LedgerVersion != 1 || partial.Data.Subcategory.Name != bento.Name {
			t.Fatalf("SubcategoryAdd(Sync) = %+v（%v）", partial, err)
		}
		if partial.Error.Code != CodeSyncIncomplete || partial.Sync == nil || partial.Sync.Error == nil || partial.Sync.Error.Code != CodeSyncAuthFailed {
			t.Errorf("error = %+v，sync = %+v", partial.Error, partial.Sync)
		}
		st, err := client.Status(ctx, StatusRequest{})
		if err != nil || st.Data.LedgerVersion != 1 || st.Data.PendingChanges == nil || *st.Data.PendingChanges != 1 || st.Data.SyncStatus != SyncStatusAuthFailed {
			t.Errorf("Status() = %+v（%v）", st, err)
		}
	})
}

func TestClientIgnoresChangesToTheTextFormat(t *testing.T) {
	t.Parallel()
	const path = "../cmd/kuramai/cmd_query.go"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reworded := strings.NewReplacer("已新增子類別 ", "ADDED ", "環境：%s", "ENV=%s", "沒有符合條件的交易。", "EMPTY", "[%s] %s (%s)%s", "<%s|%s|%s|%s>").Replace(string(raw))
	replacement := filepath.Join(t.TempDir(), "cmd_query.go")
	if err := os.WriteFile(replacement, []byte(reworded), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := newScopedRunner(buildKuramaiWithCredStore(t, map[string]string{path: replacement}))
	runner.useDataDir(t)
	client := stubClient(t, runner)
	ctx := context.Background()

	for _, tc := range []struct{ args, want string }{
		{"subcategory add --category=food --name=便當 --icon=utensils --swatch=1", "ADDED "},
		{"status", "ENV=test"},
		{"tx list", "EMPTY"},
		{"category list", "<expense|飲食|food|>"},
	} {
		resp, err := runner.Run(ctx, Request{Args: append(strings.Fields(tc.args), "--env", "test")})
		if err != nil || resp.ExitCode != 0 || !strings.HasPrefix(string(resp.Stdout), tc.want) {
			t.Fatalf("%s 的文字輸出沒有換成新格式：%d %s%s（%v）", tc.args, resp.ExitCode, resp.Stdout, resp.Stderr, err)
		}
	}

	added, err := client.SubcategoryAdd(ctx, SubcategoryAddRequest{Category: "food", Name: "早午餐", Icon: "utensils", Swatch: 1}, WriteOptions{})
	if err != nil || added.Data.Subcategory.Name != "早午餐" || added.Data.LedgerVersion != 2 {
		t.Errorf("SubcategoryAdd() = %+v（%v）", added, err)
	}
	st, err := client.Status(ctx, StatusRequest{})
	if err != nil || st.Data.Env != EnvTest || st.Data.LedgerVersion != 2 {
		t.Errorf("Status() = %+v（%v）", st, err)
	}
	txs, err := client.TxList(ctx, TxListRequest{})
	if err != nil || len(txs.Data.Transactions) != 0 || txs.Data.LedgerVersion != 2 {
		t.Errorf("TxList() = %+v（%v）", txs, err)
	}
	cats, err := client.CategoryList(ctx, CategoryListRequest{})
	if err != nil || len(cats.Data.Categories) != 13 || cats.Data.Categories[0].Name != "飲食" {
		t.Errorf("CategoryList() = %+v（%v）", cats, err)
	}
}
