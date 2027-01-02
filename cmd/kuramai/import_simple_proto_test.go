package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/cliproto"
)

const (
	simpleCSV = "日期,時間,類型,大分類,小分類,細分類,金額,備註\n" +
		"2025-01-05,12:00,支出,飲食,午餐,,100.5,機密便當\n" +
		"2025-01-07,12:00,支出,飲食,午餐,,20,機密飲料\n" +
		"2025-01-06,09:00,收入,工作,薪水,,500.125,機密薪資\n"
	simpleMap = `{"mappings":[` +
		`{"kind":"expense","major":"飲食","minor":"午餐","detail":"","subcategory_id":"lunch"},` +
		`{"kind":"income","major":"工作","minor":"薪水","detail":"","subcategory_id":"salary"}]}`
)

func liveTxCount(t *testing.T, h *cliHarness) int {
	t.Helper()
	st := openTestStore(t, filepath.Join(h.dir, "test.db"))
	defer func() { _ = st.Close() }()
	txs, err := st.RecentTransactions(context.Background(), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	return len(txs)
}

func TestImportSimpleAccountingWritesLocallyByDefault(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
	}{
		{"未配對", func(*testing.T, *writeHarness) {}},
		{"離線", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.srv.Close()
		}},
		{"狀態不明", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.mustRun(t, "status")
			breakSyncState(t, h.cliHarness)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			code, out, errOut := h.run("import", "simple-accounting", "--env", "test",
				"--file", writeTempFile(t, "in.csv", []byte(simpleCSV)), "--map", writeTempFile(t, "map.json", []byte(simpleMap)))
			if code != 0 || errOut != "" {
				t.Fatalf("= %d %q %q", code, out, errOut)
			}
			for _, want := range []string{
				"已匯入 3 筆交易（支出 2 筆合計 120.5；收入 1 筆合計 500.125）",
				"期初餘額 -379.625",
				requireSingleBackup(t, h.dir, "test.db.import.*.bak"),
				"ledger_version=1",
				"尚未上傳",
				"kuramai sync --env test",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("輸出缺少 %q：%s", want, out)
				}
			}
			h.wantNoCloudRequests(t)
			if n := liveTxCount(t, h.cliHarness); n != 3 {
				t.Errorf("本機有 %d 筆交易，要 3", n)
			}
		})
	}
}

func simpleSource(t *testing.T, csv, mapping string) cliproto.SimpleAccountingSource {
	t.Helper()
	return cliproto.SimpleAccountingSource{
		CSVPath: writeTempFile(t, "in.csv", []byte(csv)),
		MapPath: writeTempFile(t, "map.json", []byte(mapping)),
	}
}

func simpleArgs(src cliproto.SimpleAccountingSource, extra ...string) []string {
	return append([]string{"import", "simple-accounting", "--env", "test", "--file", src.CSVPath, "--map", src.MapPath}, extra...)
}

var wantSimpleSummary = cliproto.SimpleAccountingSummary{
	Count: 3,
	ImportSummary: cliproto.ImportSummary{
		ExpenseCount:        2,
		ExpenseTotalMilli:   120500,
		IncomeCount:         1,
		IncomeTotalMilli:    500125,
		OpeningBalanceMilli: -379625,
		StartDate:           "2025-01-05",
		EndDate:             "2025-01-07",
	},
}

func requireNoLedger(t *testing.T, h *cliHarness) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(h.dir, "test.db")); !os.IsNotExist(err) {
		t.Errorf("不得建立本機帳本，stat err=%v", err)
	}
}

func TestClientPreviewsSimpleAccountingWithoutWriting(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	const mapping = `{"mappings":[` +
		`{"kind":"expense","major":"飲食","minor":"午餐","detail":"","subcategory_id":"lunch"},` +
		`{"kind":"expense","major":"飲食","minor":"午餐","detail":"","subcategory_id":"dinner"}]}`
	res, err := h.client(t).PreviewSimpleAccounting(context.Background(), simpleSource(t, simpleCSV, mapping))
	if err != nil {
		t.Fatal(err)
	}
	want := cliproto.SimpleAccountingPreview{
		SimpleAccountingSummary: wantSimpleSummary,
		Unmapped: []cliproto.UnmappedSimpleCategory{
			{SimpleCategory: cliproto.SimpleCategory{Kind: "income", Major: "工作", Minor: "薪水"}, Count: 1},
		},
		MultiMapped: []cliproto.MultiMappedSimpleCategory{
			{SimpleCategory: cliproto.SimpleCategory{Kind: "expense", Major: "飲食", Minor: "午餐"}, SubcategoryIDs: []string{"dinner", "lunch"}, Count: 2},
		},
	}
	if res.Outcome != cliproto.OutcomeOK || res.Sync != nil || !reflect.DeepEqual(res.Data, want) {
		t.Errorf("預覽 = %+v", res)
	}
	requireNoLedger(t, h)
}

func TestSimpleAccountingPreviewJSONShape(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	code, out, errOut := h.run(simpleArgs(simpleSource(t, simpleCSV, simpleMap), "--preview", "--json")...)
	env := mustEnvelope(t, code, out, errOut)
	const want = `{"count":3,"expense_count":2,"expense_total_milli":120500,"income_count":1,"income_total_milli":500125,` +
		`"opening_balance_milli":-379625,"start_date":"2025-01-05","end_date":"2025-01-07","unmapped":[],"multi_mapped":[]}`
	if code != 0 || string(env.Data) != want {
		t.Errorf("= %d %s", code, env.Data)
	}
	if strings.Contains(out, "機密") {
		t.Errorf("預覽不得帶出來源備註：%s", out)
	}
}

func TestClientImportsSimpleAccountingLocally(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	res, err := h.client(t).ImportSimpleAccounting(context.Background(), cliproto.ImportSimpleAccountingRequest{
		SimpleAccountingSource: simpleSource(t, simpleCSV, simpleMap),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := cliproto.SimpleAccountingImport{
		SimpleAccountingSummary: wantSimpleSummary,
		BackupPath:              requireSingleBackup(t, h.dir, "test.db.import.*.bak"),
		LedgerVersion:           1,
	}
	if res.Outcome != cliproto.OutcomeOK || res.Sync != nil || res.Data != want {
		t.Errorf("匯入 = %+v", res)
	}
	h.wantNoCloudRequests(t)
	if n := liveTxCount(t, h.cliHarness); n != 3 {
		t.Errorf("本機有 %d 筆交易，要 3", n)
	}
}

func TestClientImportsSimpleAccountingWithSync(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	res, err := h.client(t).ImportSimpleAccounting(context.Background(), cliproto.ImportSimpleAccountingRequest{
		SimpleAccountingSource: simpleSource(t, simpleCSV, simpleMap),
		Sync:                   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != cliproto.OutcomeOK || res.Data.LedgerVersion != 1 || res.Sync == nil || !res.Sync.Uploaded || res.Sync.Seq != 1 {
		t.Errorf("匯入 = %+v sync=%+v", res, res.Sync)
	}
	if other := h.device(t); other.mustRun(t, "sync") == "" || liveTxCount(t, other.cliHarness) != 3 {
		t.Errorf("別台裝置沒有拉到匯入的交易：%v", h.srv.Keys())
	}
}

func TestSimpleAccountingSyncStopsBeforeWritingWhenPullFails(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
		code  cliproto.Code
		exit  int
	}{
		{"未配對", func(*testing.T, *writeHarness) {}, cliproto.CodeSyncNotPaired, 1},
		{"網路錯誤", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.hook.listErr = errors.New("dial tcp: no route")
		}, cliproto.CodeSyncFailed, 1},
		{"憑證失效", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.srv.SetAccessKeyID("rotated")
		}, cliproto.CodeSyncAuthFailed, 4},
		{"狀態不明", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.mustRun(t, "status")
			breakSyncState(t, h.cliHarness)
		}, cliproto.CodeSyncStateUnknown, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			code, out, errOut := h.run(simpleArgs(simpleSource(t, simpleCSV, simpleMap), "--sync", "--json")...)
			env := mustEnvelope(t, code, out, errOut)
			if code != tc.exit || env.Outcome != cliproto.OutcomeError || env.Error.Code != tc.code {
				t.Errorf("= %d %s", code, out)
			}
			backups, _ := filepath.Glob(filepath.Join(h.dir, "test.db.import.*.bak"))
			if len(backups) != 0 || liveTxCount(t, h.cliHarness) != 0 || len(h.srv.Keys()) != 0 {
				t.Errorf("拉取失敗仍有寫入：備份 %v，雲端快照 %v", backups, h.srv.Keys())
			}
		})
	}
}

func TestSimpleAccountingSyncReportsPartialWhenPushFails(t *testing.T) {
	t.Parallel()
	newBroken := func(t *testing.T) *writeHarness {
		h := newWriteHarness(t)
		h.pair(t)
		h.hook.putErr = errors.New("connection reset")
		return h
	}

	t.Run("json", func(t *testing.T) {
		h := newBroken(t)
		src := simpleSource(t, simpleCSV, simpleMap)
		req := cliproto.ImportSimpleAccountingRequest{SimpleAccountingSource: src, Sync: true}
		res, err := h.client(t).ImportSimpleAccounting(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if res.Outcome != cliproto.OutcomePartial || res.Error.Code != cliproto.CodeSyncIncomplete {
			t.Errorf("= %+v", res)
		}
		if res.Sync == nil || res.Sync.Uploaded || res.Sync.Error == nil || res.Sync.Error.Code != cliproto.CodeSyncFailed {
			t.Errorf("sync = %+v", res.Sync)
		}
		if res.Data.SimpleAccountingSummary != wantSimpleSummary || res.Data.LedgerVersion != 1 || res.Data.BackupPath == "" {
			t.Errorf("data = %+v", res.Data)
		}
		if n := liveTxCount(t, h.cliHarness); n != 3 {
			t.Errorf("partial 必須保留本機寫入，得到 %d 筆", n)
		}

		h.hook.putErr = nil
		if _, err := h.client(t).ImportSimpleAccounting(context.Background(), req); err == nil {
			t.Error("重複匯入必須被拒絕")
		}
		if code, _, errOut := h.run("sync", "--env", "test"); code != 0 || len(h.srv.Keys()) != 1 {
			t.Errorf("補傳 = %d %s %v", code, errOut, h.srv.Keys())
		}
	})

	t.Run("text", func(t *testing.T) {
		h := newBroken(t)
		code, out, errOut := h.run(simpleArgs(simpleSource(t, simpleCSV, simpleMap), "--sync")...)
		if code != 5 {
			t.Fatalf("exit code = %d，要 5：%q %q", code, out, errOut)
		}
		for _, want := range []string{"已匯入 3 筆交易", "本機已經寫入", "雲端同步沒有完成", "不得重複匯入", "kuramai sync --env test"} {
			if !strings.Contains(out, want) {
				t.Errorf("stdout 缺少 %q：%q", want, out)
			}
		}
		if strings.Contains(out, "已上傳快照") {
			t.Errorf("上傳失敗時不得宣稱已上傳：%q", out)
		}
		if !strings.Contains(errOut, "本機已經寫入") || !strings.Contains(errOut, "connection reset") {
			t.Errorf("stderr = %q", errOut)
		}
	})
}

func TestSimpleAccountingPreviewRejectsSync(t *testing.T) {
	t.Parallel()
	h := newWriteHarness(t)
	h.pair(t)
	src := simpleSource(t, simpleCSV, simpleMap)
	code, out, errOut := h.run(simpleArgs(src, "--preview", "--sync", "--json")...)
	if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error == nil || env.Error.Code != cliproto.CodeUsage {
		t.Errorf("= %d %s", code, out)
	}
	if code, out, errOut := h.run(simpleArgs(src, "--sync", "--preview")...); code != 2 || out != "" || !strings.Contains(errOut, "--preview") {
		t.Errorf("文字模式 = %d %q %q", code, out, errOut)
	}
	h.wantNoCloudRequests(t)
	requireNoLedger(t, h.cliHarness)
}

func TestSimpleAccountingImportErrorsAreStructured(t *testing.T) {
	t.Parallel()
	const header = "日期,時間,類型,大分類,小分類,細分類,金額,備註\n"
	cases := []struct {
		name    string
		csv     string
		mapping string
		code    cliproto.Code
		message string
	}{
		{"CSV 格式錯誤", header + "2025-01-05,12:00,支出,飲食,午餐,,abc,機密便當\n", simpleMap, cliproto.CodeUsage, "第 2 列"},
		{"對應檔不是 JSON", simpleCSV, "{", cliproto.CodeUsage, "解析對應檔"},
		{"漏對分類", simpleCSV, `{"mappings":[]}`, cliproto.CodeUsage, "漏對分類"},
		{"規則錯誤", simpleCSV, strings.Replace(simpleMap, `"lunch"`, `"salary"`, 1), cliproto.CodeInvalidSubcategory, "第 2 列"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			code, out, errOut := h.run(simpleArgs(simpleSource(t, tc.csv, tc.mapping), "--json")...)
			env := mustEnvelope(t, code, out, errOut)
			if code != 2 || env.Error == nil || env.Error.Code != tc.code || !strings.Contains(env.Error.Message, tc.message) {
				t.Errorf("= %d %s", code, out)
			}
			if strings.Contains(out, "機密") {
				t.Errorf("錯誤不得帶出來源備註：%s", out)
			}
			if n := liveTxCount(t, h); n != 0 {
				t.Errorf("失敗後帳本有 %d 筆交易", n)
			}
		})
	}
	t.Run("找不到檔案", func(t *testing.T) {
		h := newHarness(t)
		src := simpleSource(t, simpleCSV, simpleMap)
		for _, broken := range []cliproto.SimpleAccountingSource{
			{CSVPath: src.CSVPath + ".missing", MapPath: src.MapPath},
			{CSVPath: src.CSVPath, MapPath: src.MapPath + ".missing"},
		} {
			code, out, errOut := h.run(simpleArgs(broken, "--json")...)
			if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != cliproto.CodeUsage {
				t.Errorf("= %d %s", code, out)
			}
		}
	})
}
