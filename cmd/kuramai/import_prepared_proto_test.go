package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/cliproto"
)

const preparedProtoBody = `{
  "version": 1,
  "subcategories": [
    {"id": "resale", "category_id": "trade", "kind": "income", "name": "二手代購", "icon": "hand-coins", "swatch": 7},
    {"id": "lunch", "category_id": "food", "kind": "expense", "name": "午餐", "swatch": 1}
  ],
  "merchants": [{"id": "seven", "name": "7-11"}, {"id": "jifa", "name": "吉發藥局"}],
  "tags": [{"id": "travel", "name": "旅遊"}, {"id": "proxy", "name": "代購"}, {"id": "gift", "name": "送禮"}],
  "transactions": [
    {"date": "2025-01-07", "kind": "income", "subcategory_id": "resale", "amount": 500, "item": "舊鍵盤", "tag_ids": ["travel"]},
    {"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 120.5, "merchant_id": "seven"},
    {"date": "2025-01-06", "kind": "expense", "subcategory_id": "medicine", "amount": 90, "merchant_id": "jifa"}
  ]
}`

func breakSyncState(t *testing.T, h *writeHarness) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.dir, "test.sync_state.json"), []byte("{壞"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func requireImportedTransactions(t *testing.T, h *writeHarness, want int) {
	t.Helper()
	st := openTestStore(t, filepath.Join(h.dir, "test.db"))
	defer func() { _ = st.Close() }()
	txs, err := st.RecentTransactions(context.Background(), "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != want {
		t.Errorf("本機存活交易 = %d，要 %d", len(txs), want)
	}
}

func TestImportPreparedTextIsLocalOnlyByDefault(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
	}{
		{"未配對", func(*testing.T, *writeHarness) {}},
		{"離線", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.hook.listErr = errors.New("dial tcp: no route")
			h.hook.putErr = h.hook.listErr
		}},
		{"同步狀態不明", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			breakSyncState(t, h)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
			code, out, errOut := h.run("import", "prepared", "--env", "test", "--file", path)
			if code != 0 || errOut != "" {
				t.Fatalf("= %d %q %q", code, out, errOut)
			}
			for _, want := range []string{"已匯入 3 筆交易", "子類別 1、店家 2、標籤 3", "本機備份：", "尚未上傳", "kuramai sync --env test"} {
				if !strings.Contains(out, want) {
					t.Errorf("stdout 缺少 %q：%s", want, out)
				}
			}
			if len(h.calls) != 0 {
				t.Errorf("預設匯入不得碰雲端：%v", h.calls)
			}
			requireImportedTransactions(t, h, 3)
			requireSingleBackup(t, h.dir, "test.db.import.*.bak")
		})
	}
}

func TestImportPreparedTextPartialForbidsReimport(t *testing.T) {
	h := newWriteHarness(t)
	h.pair(t)
	h.hook.putErr = errors.New("connection reset")
	path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
	code, out, errOut := h.run("import", "prepared", "--env", "test", "--file", path, "--sync")
	if code != 5 {
		t.Fatalf("= %d %q %q", code, out, errOut)
	}
	for _, want := range []string{"已匯入 3 筆交易", "不得重複匯入", "kuramai sync --env test"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout 缺少 %q：%s", want, out)
		}
	}
	if strings.Contains(out, "已整批上傳") {
		t.Errorf("上傳失敗不得宣稱已上傳：%s", out)
	}
	if !strings.Contains(errOut, "本機已經寫入") || !strings.Contains(errOut, "connection reset") {
		t.Errorf("stderr = %q", errOut)
	}
	requireImportedTransactions(t, h, 3)
}

func TestImportPreparedRejectsPreviewWithSync(t *testing.T) {
	h := newWriteHarness(t)
	h.pair(t)
	h.calls = nil
	path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
	code, out, errOut := h.run("import", "prepared", "--env", "test", "--file", path, "--preview", "--sync")
	if code != 2 || out != "" || !strings.Contains(errOut, "--preview 不得與 --sync 同時傳入") {
		t.Errorf("= %d %q %q", code, out, errOut)
	}
	if len(h.calls) != 0 {
		t.Errorf("旗標互斥不得碰雲端：%v", h.calls)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "test.db")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("旗標互斥不得建立帳本：%v", err)
	}
}

func preparedTotals() cliproto.ImportPreparedTotals {
	return cliproto.ImportPreparedTotals{
		TransactionCount:    3,
		ExpenseCount:        2,
		ExpenseTotalMilli:   210_500,
		IncomeCount:         1,
		IncomeTotalMilli:    500_000,
		OpeningBalanceMilli: -289_500,
		StartDate:           "2025-01-05",
		EndDate:             "2025-01-07",
	}
}

func requirePreparedResult(t *testing.T, h *writeHarness, got cliproto.ImportPreparedResult) {
	t.Helper()
	if got.ImportPreparedTotals != preparedTotals() {
		t.Errorf("匯入摘要 = %+v", got.ImportPreparedTotals)
	}
	if got.AddedSubcategoryCount != 1 || got.AddedMerchantCount != 2 || got.AddedTagCount != 3 {
		t.Errorf("新增設定 = %+v", got)
	}
	if want := requireSingleBackup(t, h.dir, "test.db.import.*.bak"); got.BackupPath != want {
		t.Errorf("backup_path = %q，要 %q", got.BackupPath, want)
	}
	st := openTestStore(t, filepath.Join(h.dir, "test.db"))
	defer func() { _ = st.Close() }()
	version, err := st.LedgerVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.LedgerVersion == 0 || got.LedgerVersion != version {
		t.Errorf("ledger_version = %d，帳本是 %d", got.LedgerVersion, version)
	}
	requireImportedTransactions(t, h, 3)
}

func TestClientPreviewImportPrepared(t *testing.T) {
	h := newWriteHarness(t)
	path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
	res, err := h.client(t).PreviewImportPrepared(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	want := cliproto.ImportPreparedPreview{ImportPreparedTotals: preparedTotals(), SubcategoryCount: 2, MerchantCount: 2, TagCount: 3}
	if res.Outcome != cliproto.OutcomeOK || res.Sync != nil || res.Data != want {
		t.Errorf("= %+v", res)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "test.db")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("預覽不得建立帳本：%v", err)
	}
}

func TestImportPreparedPreviewJSONFieldNames(t *testing.T) {
	h := newHarness(t)
	path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
	code, out, errOut := h.run("import", "prepared", "--env", "test", "--file", path, "--preview", "--json")
	env := mustEnvelope(t, code, out, errOut)
	const want = `{"transaction_count":3,"expense_count":2,"expense_total_milli":210500,"income_count":1,"income_total_milli":500000,` +
		`"opening_balance_milli":-289500,"start_date":"2025-01-05","end_date":"2025-01-07","subcategory_count":2,"merchant_count":2,"tag_count":3}`
	if code != 0 || string(env.Data) != want {
		t.Errorf("= %d %s", code, out)
	}
}

func TestClientImportPreparedIsLocalOnlyByDefault(t *testing.T) {
	h := newWriteHarness(t)
	breakSyncState(t, h)
	path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
	res, err := h.client(t).ImportPrepared(context.Background(), cliproto.ImportPreparedRequest{File: path})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != cliproto.OutcomeOK || res.Sync != nil || len(h.calls) != 0 {
		t.Errorf("= %+v，雲端呼叫 %v", res, h.calls)
	}
	requirePreparedResult(t, h, res.Data)
}

func TestClientImportPreparedWithSyncUploads(t *testing.T) {
	h := newWriteHarness(t)
	h.pair(t)
	path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
	res, err := h.client(t).ImportPrepared(context.Background(), cliproto.ImportPreparedRequest{File: path, Sync: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != cliproto.OutcomeOK || res.Sync == nil || !res.Sync.Uploaded || res.Sync.Seq != 1 {
		t.Errorf("= %+v", res)
	}
	if len(h.calls) < 2 || h.calls[0] != "list" || h.calls[1] != "put" {
		t.Errorf("順序 = %v，要先拉取再上傳", h.calls)
	}
	requirePreparedResult(t, h, res.Data)
}

func TestClientImportPreparedPartialKeepsTheSummary(t *testing.T) {
	h := newWriteHarness(t)
	h.pair(t)
	h.hook.putErr = errors.New("connection reset")
	path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
	res, err := h.client(t).ImportPrepared(context.Background(), cliproto.ImportPreparedRequest{File: path, Sync: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != cliproto.OutcomePartial || res.Error == nil || res.Error.Code != cliproto.CodeSyncIncomplete {
		t.Fatalf("= %+v", res)
	}
	if res.Sync == nil || res.Sync.Uploaded || res.Sync.Error == nil || res.Sync.Error.Code != cliproto.CodeSyncFailed {
		t.Errorf("sync = %+v", res.Sync)
	}
	requirePreparedResult(t, h, res.Data)
}

func TestImportPreparedStopsBeforeWriteWhenPullFails(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
		code  cliproto.Code
	}{
		{"未配對", func(*testing.T, *writeHarness) {}, cliproto.CodeSyncNotPaired},
		{"離線", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.hook.listErr = errors.New("dial tcp: no route")
		}, cliproto.CodeSyncFailed},
		{"同步狀態不明", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			breakSyncState(t, h)
		}, cliproto.CodeSyncStateUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
			code, out, errOut := h.run("import", "prepared", "--env", "test", "--file", path, "--sync", "--json")
			env := mustEnvelope(t, code, out, errOut)
			if code != 1 || env.Outcome != cliproto.OutcomeError || env.Error.Code != tc.code {
				t.Errorf("= %d %s", code, out)
			}
			requireImportedTransactions(t, h, 0)
			if backups, err := filepath.Glob(filepath.Join(h.dir, "test.db.import.*.bak")); err != nil || len(backups) != 0 {
				t.Errorf("拉取失敗仍開始匯入：%v（%v）", backups, err)
			}
		})
	}
}

func TestImportPreparedJSONErrorsAreStable(t *testing.T) {
	const lunchTx = `"transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100}]`
	cases := []struct {
		name string
		body string
		code cliproto.Code
		want string
	}{
		{"格式錯誤", `{"version": 1, "transactions": [`, cliproto.CodeUsage, "解析匯入檔"},
		{"版本不支援", `{"version": 2, ` + lunchTx + `}`, cliproto.CodeUsage, "不支援的匯入檔版本"},
		{"設定衝突", `{"version": 1, "tags": [{"id": "non-essential", "name": "改名衝突"}], ` + lunchTx + `}`, cliproto.CodeUsage, "既有標籤名稱衝突"},
		{"圖示無效", `{"version": 1, "subcategories": [{"id": "bad", "category_id": "living", "kind": "expense", "name": "測試", "icon": "not-an-icon", "swatch": 1}], ` + lunchTx + `}`, cliproto.CodeInvalidIcon, "subcategories[0] (bad)"},
		{"店家重名", `{"version": 1, "merchants": [{"id": "m1", "name": "7-11"}, {"id": "m2", "name": "7-11"}], ` + lunchTx + `}`, cliproto.CodeDuplicateName, "merchants[1] (m2)"},
	}
	for _, tc := range cases {
		for _, extra := range [][]string{nil, {"--preview"}} {
			t.Run(strings.Join(append([]string{tc.name}, extra...), " "), func(t *testing.T) {
				h := newWriteHarness(t)
				path := writeTempFile(t, "bad.json", []byte(tc.body))
				code, out, errOut := h.run(append([]string{"import", "prepared", "--env", "test", "--json", "--file", path}, extra...)...)
				env := mustEnvelope(t, code, out, errOut)
				if code != 2 || env.Error == nil || env.Error.Code != tc.code || !strings.Contains(env.Error.Message, tc.want) {
					t.Errorf("= %d %s", code, out)
				}
				if extra == nil {
					requireImportedTransactions(t, h, 0)
				}
			})
		}
	}
}

func TestImportPreparedJSONUsageErrors(t *testing.T) {
	path := writeTempFile(t, "prepared.json", []byte(preparedProtoBody))
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"預覽與同步併用", []string{"--file", path, "--preview", "--sync"}, "--preview 不得與 --sync 同時傳入"},
		{"缺少檔案旗標", []string{"--sync"}, "必須提供 --file"},
		{"找不到檔案", []string{"--file", path + ".missing"}, "讀取匯入檔"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			code, out, errOut := h.run(append([]string{"import", "prepared", "--env", "test", "--json"}, tc.args...)...)
			env := mustEnvelope(t, code, out, errOut)
			if code != 2 || env.Error == nil || env.Error.Code != cliproto.CodeUsage || !strings.Contains(env.Error.Message, tc.want) {
				t.Errorf("= %d %s", code, out)
			}
			if _, err := os.Stat(filepath.Join(h.dir, "test.db")); len(h.calls) != 0 || !errors.Is(err, os.ErrNotExist) {
				t.Errorf("用法錯誤不得碰雲端或帳本：%v %v", h.calls, err)
			}
		})
	}
}
