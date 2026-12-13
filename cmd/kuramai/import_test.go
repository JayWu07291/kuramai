package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

func writeFixtureFile(t *testing.T, dir, name string, content []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func requireSingleBackup(t *testing.T, dir, pattern string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil || len(matches) != 1 {
		t.Fatalf("應產生 1 份 %s，找到 %v（err=%v）", pattern, matches, err)
	}
	return matches[0]
}

func TestImportSimpleAccountingPreviewAndPrivacy(t *testing.T) {
	h := newHarness(t)
	fxDir := t.TempDir()

	secretItem1 := "超機密便當品項ALPHA"
	secretItem2 := "超機密薪資備註BETA"
	secretItem3 := "超機密漏對品項GAMMA"
	secretItem4 := "超機密多重品項DELTA"

	csvBody := "\xef\xbb\xbf" + strings.Join([]string{
		"更新日期,日期,時間,類型,大分類,小分類,細分類,金額,備註,多餘欄位",
		"2025-01-10,2025/1/5,08:30,支出,飲食,午餐,便當,\"1,200.5\"," + secretItem1 + ",ignore",
		"2025-01-10,2025-01-05,12:00,支出,飲食,午餐,便當, 0 ," + secretItem1 + ",ignore",
		"2025-01-11,2025/01/06,09:00,收入,工作,薪水,,\"50,000.125\"," + secretItem2 + ",ignore",
		"2025-01-12,2025-1-7,15:00,支出,飲食,飲料,手搖,65," + secretItem3 + ",ignore",
		"2025-01-13,2025/01/08,18:00,支出,消費,日用,,200," + secretItem4 + ",ignore",
	}, "\r\n") + "\r\n"

	mapJSON := `{
  "mappings": [
    {"kind": "expense", "major": "飲食", "minor": "午餐", "detail": "便當", "subcategory_id": "lunch"},
    {"kind": "income", "major": "工作", "minor": "薪水", "detail": "", "subcategory_id": "salary"},
    {"kind": "expense", "major": "消費", "minor": "日用", "detail": "", "subcategory_id": "daily-goods"},
    {"kind": "expense", "major": "消費", "minor": "日用", "detail": "", "subcategory_id": "other-expense"}
  ]
}`
	csvPath := writeFixtureFile(t, fxDir, "export.csv", []byte(csvBody))
	mapPath := writeFixtureFile(t, fxDir, "map.json", []byte(mapJSON))

	code, out, errOut := h.run("import", "--env", "test", "simple-accounting", "--file", csvPath, "--map", mapPath, "--preview")
	if code != exitOK {
		t.Fatalf("preview 失敗 code=%d stdout=%q stderr=%q", code, out, errOut)
	}

	combined := out + "\n" + errOut
	for _, secret := range []string{secretItem1, secretItem2, secretItem3, secretItem4} {
		if strings.Contains(combined, secret) {
			t.Fatalf("預覽輸出洩漏了來源 CSV 備註（品項）%q：\n%s", secret, combined)
		}
	}

	for _, want := range []string{"5", "1465.5", "50000.125", "飲食", "飲料", "手搖", "消費", "日用", "daily-goods", "other-expense"} {
		if !strings.Contains(out, want) {
			t.Errorf("預覽輸出缺少 %q：\n%s", want, out)
		}
	}

	if _, err := os.Stat(filepath.Join(h.dir, "test.db")); !os.IsNotExist(err) {
		t.Errorf("預覽模式不應建立本機 test.db，stat err=%v", err)
	}
}

func TestImportSimpleAccountingRejectsMalformedCSVWithRowNumber(t *testing.T) {
	fxDir := t.TempDir()
	validMap := writeFixtureFile(t, fxDir, "map.json", []byte(`{"mappings":[{"kind":"expense","major":"飲食","minor":"午餐","detail":"","subcategory_id":"lunch"}]}`))

	cases := []struct {
		name     string
		csv      string
		wantSub  string
		wantCode int
	}{
		{
			name:     "missing required header",
			csv:      "日期,時間,類型,大分類,小分類,金額,備註\n2025-01-01,10:00,支出,飲食,午餐,100,便當\n",
			wantSub:  "細分類",
			wantCode: exitUsage,
		},
		{
			name:     "negative amount reports row",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n2025-01-01,10:00,支出,飲食,午餐,,100,便當\n2025-01-02,10:00,支出,飲食,午餐,,-50,退款\n",
			wantSub:  "第 3 列",
			wantCode: exitUsage,
		},
		{
			name:     "non-numeric amount reports row",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n2025-01-01,10:00,支出,飲食,午餐,,abc,便當\n",
			wantSub:  "第 2 列",
			wantCode: exitUsage,
		},
		{
			name:     "more than 3 decimals reports row",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n2025-01-01,10:00,支出,飲食,午餐,,10.1234,便當\n",
			wantSub:  "第 2 列",
			wantCode: exitUsage,
		},
		{
			name:     "comma in fractional part reports row",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n2025-01-01,10:00,支出,飲食,午餐,,\"100.1,2\",便當\n",
			wantSub:  "第 2 列",
			wantCode: exitUsage,
		},
		{
			name:     "malformed thousands comma reports row",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n2025-01-01,10:00,支出,飲食,午餐,,\"1,2,3\",便當\n",
			wantSub:  "第 2 列",
			wantCode: exitUsage,
		},
		{
			name:     "leading comma amount reports row",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n2025-01-01,10:00,支出,飲食,午餐,,\",100\",便當\n",
			wantSub:  "第 2 列",
			wantCode: exitUsage,
		},
		{
			name:     "invalid date reports row",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n2025-01-01,10:00,支出,飲食,午餐,,100,便當\n2025-02-30,10:00,支出,飲食,午餐,,100,便當\n",
			wantSub:  "第 3 列",
			wantCode: exitUsage,
		},
		{
			name:     "invalid kind reports row",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n2025-01-01,10:00,轉帳,飲食,午餐,,100,便當\n",
			wantSub:  "第 2 列",
			wantCode: exitUsage,
		},
		{
			name:     "header only empty data",
			csv:      "日期,時間,類型,大分類,小分類,細分類,金額,備註\n",
			wantSub:  "沒有",
			wantCode: exitUsage,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := writeFixtureFile(t, fxDir, strings.ReplaceAll(tc.name, " ", "_")+".csv", []byte(tc.csv))
			code, _, errOut := h.run("--env", "test", "import", "simple-accounting", "--file", p, "--map", validMap, "--preview")
			if code != tc.wantCode {
				t.Fatalf("code=%d，要 %d；stderr=%q", code, tc.wantCode, errOut)
			}
			if !strings.Contains(errOut, tc.wantSub) {
				t.Fatalf("stderr=%q，要包含 %q", errOut, tc.wantSub)
			}
		})
	}
}

func initPairedTestEnv(t *testing.T, h *cliHarness, srv *r2fake.Server) {
	t.Helper()
	code, _, errOut := h.run("init", "--env", "test",
		"--endpoint", srv.URL, "--bucket", srv.Bucket,
		"--access-key", "test-access", "--secret-key", "test-secret")
	if code != exitOK {
		t.Fatalf("init 失敗 code=%d stderr=%s", code, errOut)
	}
}

func TestImportSimpleAccountingRefusesUnpairedMappingIssuesAndNonEmptyLedger(t *testing.T) {
	fxDir := t.TempDir()
	validCSV := writeFixtureFile(t, fxDir, "valid.csv", []byte(
		"日期,時間,類型,大分類,小分類,細分類,金額,備註\n"+
			"2025-01-05,12:00,支出,飲食,午餐,,100,便當\n",
	))
	validMap := writeFixtureFile(t, fxDir, "valid_map.json", []byte(
		`{"mappings":[{"kind":"expense","major":"飲食","minor":"午餐","detail":"","subcategory_id":"lunch"}]}`,
	))
	unmappedMap := writeFixtureFile(t, fxDir, "unmapped_map.json", []byte(`{"mappings":[]}`))
	multiMap := writeFixtureFile(t, fxDir, "multi_map.json", []byte(
		`{"mappings":[`+
			`{"kind":"expense","major":"飲食","minor":"午餐","detail":"","subcategory_id":"lunch"},`+
			`{"kind":"expense","major":"飲食","minor":"午餐","detail":"","subcategory_id":"dinner"}`+
			`]}`,
	))

	t.Run("unpaired R2 returns exit 1 without creating db", func(t *testing.T) {
		h := newHarness(t)
		code, _, errOut := h.run("import", "simple-accounting", "--env", "test", "--file", validCSV, "--map", validMap)
		if code != exitErr {
			t.Fatalf("未配對 R2 得到 code=%d，要 %d；stderr=%q", code, exitErr, errOut)
		}
		if !strings.Contains(errOut, "尚未配對") {
			t.Errorf("stderr 缺少未配對提示：%q", errOut)
		}
		if _, err := os.Stat(filepath.Join(h.dir, "test.db")); !os.IsNotExist(err) {
			t.Errorf("未配對拒絕時不應建立本機 test.db")
		}
	})

	t.Run("unmapped category refuses write", func(t *testing.T) {
		srv := r2fake.New("kuramai-test", "test-access", time.Now)
		t.Cleanup(srv.Close)
		h := newHarness(t)
		initPairedTestEnv(t, h, srv)

		code, _, errOut := h.run("import", "simple-accounting", "--env", "test", "--file", validCSV, "--map", unmappedMap)
		if code == exitOK {
			t.Fatalf("漏對分類應該拒絕寫入")
		}
		if !strings.Contains(errOut, "漏對") || !strings.Contains(errOut, "飲食") {
			t.Errorf("stderr 應列出漏對分類：%q", errOut)
		}
		if len(srv.Keys()) != 0 {
			t.Errorf("漏對拒絕不應上傳快照：%v", srv.Keys())
		}
	})

	t.Run("multi-mapped category refuses write", func(t *testing.T) {
		srv := r2fake.New("kuramai-test", "test-access", time.Now)
		t.Cleanup(srv.Close)
		h := newHarness(t)
		initPairedTestEnv(t, h, srv)

		code, _, errOut := h.run("import", "simple-accounting", "--env", "test", "--file", validCSV, "--map", multiMap)
		if code == exitOK {
			t.Fatalf("多重對應分類應該拒絕寫入")
		}
		if !strings.Contains(errOut, "多重對應") || !strings.Contains(errOut, "lunch") || !strings.Contains(errOut, "dinner") {
			t.Errorf("stderr 應列出多重對應分類與候選子類別：%q", errOut)
		}
		if len(srv.Keys()) != 0 {
			t.Errorf("多重對應拒絕不應上傳快照：%v", srv.Keys())
		}
	})

	t.Run("ledger with existing live non-opening transaction refuses write", func(t *testing.T) {
		srv := r2fake.New("kuramai-test", "test-access", time.Now)
		t.Cleanup(srv.Close)
		h := newHarness(t)
		initPairedTestEnv(t, h, srv)

		st := openTestStore(t, filepath.Join(h.dir, "test.db"))
		cash := rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: rules.HomeCurrency, Icon: "wallet", SortOrder: 1}
		_, err := st.Commit(context.Background(), []rules.Change{
			rules.SavePaymentAccount{Account: cash},
			rules.NewTransaction{
				TxID:      rules.OpeningTxID(cash.ID),
				CreatedAt: h.now,
				Entry:     rules.OpeningBalance{Date: "2025-01-01", PaymentAccountID: cash.ID, Amount: 1000 * rules.AmountScale},
			},
			rules.NewTransaction{
				TxID:      "existing-tx-1",
				CreatedAt: h.now,
				Entry:     rules.Expense{Date: "2025-01-02", Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: cash.ID, PaymentMethod: rules.MethodCash, Amount: 80 * rules.AmountScale, Currency: rules.HomeCurrency},
			},
		}, h.now, rules.Rates{})
		_ = st.Close()
		if err != nil {
			t.Fatal(err)
		}

		code, _, errOut := h.run("import", "simple-accounting", "--env", "test", "--file", validCSV, "--map", validMap)
		if code == exitOK {
			t.Fatalf("帳本已有存活非期初交易應該拒絕寫入")
		}
		if !strings.Contains(errOut, "非期初") {
			t.Errorf("stderr 應說明帳本已有非期初交易：%q", errOut)
		}
		if len(srv.Keys()) != 0 {
			t.Errorf("非空帳本拒絕不應上傳快照：%v", srv.Keys())
		}
	})
}

func TestImportSimpleAccountingAtomicImportAndSnapshotPush(t *testing.T) {
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	initPairedTestEnv(t, h, srv)

	fxDir := t.TempDir()
	csvBody := "\xef\xbb\xbf" + strings.Join([]string{
		"更新日期,日期,時間,類型,大分類,小分類,細分類,金額,備註",
		"2025-01-10,2025/1/5,08:00,支出,飲食,午餐,便當,\"1,200.5\",排骨便當",
		"2025-01-10,2025/1/5,08:00,支出,飲食,午餐,便當,\"1,200.5\",排骨便當",
		"2025-01-10,2025-01-05,12:00,支出,飲食,午餐,便當,0,免費試吃",
		"2025-01-10,2025/01/05,18:00,收入,工作,薪水,,\"50,000.125\",一月薪資",
		"2025-01-11,2025-1-6,09:00,支出,飲食,午餐,便當,85,",
		"2025-01-11,2025-01-06,12:00,支出,飲食,午餐,便當, 120.25 ,咖哩飯",
	}, "\r\n") + "\r\n"

	mapJSON := `{
  "mappings": [
    {"kind": "expense", "major": "飲食", "minor": "午餐", "detail": "便當", "subcategory_id": "lunch"},
    {"kind": "income", "major": "工作", "minor": "薪水", "detail": "", "subcategory_id": "salary"}
  ]
}`
	csvPath := writeFixtureFile(t, fxDir, "import.csv", []byte(csvBody))
	mapPath := writeFixtureFile(t, fxDir, "map.json", []byte(mapJSON))

	code, out, errOut := h.run("import", "simple-accounting", "--env", "test", "--file", csvPath, "--map", mapPath)
	if code != exitOK {
		t.Fatalf("正式匯入失敗 code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	for _, secret := range []string{"排骨便當", "免費試吃", "一月薪資", "咖哩飯"} {
		if strings.Contains(out, secret) {
			t.Errorf("匯入摘要不應印出來源 CSV 備註 %q：%s", secret, out)
		}
	}

	backupPath := requireSingleBackup(t, h.dir, "test.db.import.*.bak")
	if !strings.Contains(out, backupPath) {
		t.Errorf("匯入輸出應回報本機備份路徑 %q：%s", backupPath, out)
	}

	if keys := srv.Keys(); len(keys) != 1 || keys[0] != "snapshots/0000000001.enc" {
		t.Fatalf("應整批上傳 1 份快照，收到 %v", keys)
	}

	st := openTestStore(t, filepath.Join(h.dir, "test.db"))
	defer func() { _ = st.Close() }()

	if ver, err := st.LedgerVersion(context.Background()); err != nil || ver != 1 {
		t.Fatalf("單次 CommitSequence 後 ledger_version=%d（err=%v），要 1", ver, err)
	}

	accts, err := st.Accounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(accts.CashAndBank) != 0 || len(accts.Archived) != 1 {
		t.Fatalf("帳戶分組不符：cashAndBank=%d archived=%d", len(accts.CashAndBank), len(accts.Archived))
	}
	sa := accts.Archived[0]
	if sa.Account.Name != "簡單記帳" || sa.Account.Kind != rules.AccountCash || sa.Account.Currency != rules.HomeCurrency || !sa.Account.Archived {
		t.Fatalf("「簡單記帳」帳戶屬性不符：%+v", sa.Account)
	}
	if sa.Balance != 0 {
		t.Fatalf("「簡單記帳」期末餘額=%d，要 0", sa.Balance)
	}
	if sa.OpeningDate != "2025-01-05" {
		t.Fatalf("「簡單記帳」開帳日=%q，要 2025-01-05", sa.OpeningDate)
	}

	detail, err := st.AccountDetail(context.Background(), sa.Account.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantOpening := (1200500 + 1200500 + 0 + 85000 + 120250) - int64(50000125)
	if detail.OpeningRow == nil || detail.OpeningRow.Row.OrigAmount != wantOpening {
		t.Fatalf("期初餘額列=%+v，要 %d", detail.OpeningRow, wantOpening)
	}

	txs, err := st.RecentTransactions(context.Background(), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 6 {
		t.Fatalf("匯入筆數=%d，要 6（含完全相同列與 0 元列）", len(txs))
	}

	var day1Created []string
	var day2Created []string
	identicalCount := 0
	zeroCount := 0
	emptyFallbackSeen := false
	for _, tv := range txs {
		r := tv.Row
		if r.Note != nil {
			t.Errorf("匯入交易 %s 的 Kuramai 備註必須為空，收到 %q", r.ID, *r.Note)
		}
		if r.MerchantID != nil || len(r.TagIDs) != 0 {
			t.Errorf("匯入交易 %s 不應有店家或標籤", r.ID)
		}
		if r.Kind == rules.KindExpense {
			if r.PaymentMethod == nil || *r.PaymentMethod != rules.MethodCash {
				t.Errorf("支出交易 %s 付款方式應為 cash，收到 %v", r.ID, r.PaymentMethod)
			}
		}
		if r.Kind == rules.KindIncome && r.PaymentMethod != nil {
			t.Errorf("收入交易 %s 不應有付款方式，收到 %v", r.ID, *r.PaymentMethod)
		}
		if r.Date == "2025-01-05" {
			day1Created = append(day1Created, r.CreatedAt)
		}
		if r.Date == "2025-01-06" {
			day2Created = append(day2Created, r.CreatedAt)
		}
		if r.Item == "排骨便當" && r.OrigAmount == 1200500 {
			identicalCount++
		}
		if r.Item == "免費試吃" && r.OrigAmount == 0 {
			zeroCount++
		}
		if r.Date == "2025-01-06" && r.OrigAmount == 85000 && r.Item == "午餐" {
			emptyFallbackSeen = true
		}
	}
	if identicalCount != 2 {
		t.Errorf("8 欄完全相同列匯入 %d 筆，要 2 筆", identicalCount)
	}
	if zeroCount != 1 {
		t.Errorf("0 元列匯入 %d 筆，要 1 筆", zeroCount)
	}
	if !emptyFallbackSeen {
		t.Errorf("空白備註列應依規則填入子類別名稱「午餐」")
	}

	wantDay1 := []string{
		"2025-01-04T16:00:03Z",
		"2025-01-04T16:00:02Z",
		"2025-01-04T16:00:01Z",
		"2025-01-04T16:00:00Z",
	}
	if strings.Join(day1Created, ",") != strings.Join(wantDay1, ",") {
		t.Errorf("2025-01-05 created_at（新到舊）=%v，要 %v", day1Created, wantDay1)
	}
	wantDay2 := []string{
		"2025-01-05T16:00:01Z",
		"2025-01-05T16:00:00Z",
	}
	if strings.Join(day2Created, ",") != strings.Join(wantDay2, ",") {
		t.Errorf("2025-01-06 created_at（新到舊）=%v，要 %v", day2Created, wantDay2)
	}
}

func TestImportSimpleAccountingPullsRemoteAndAllowsOpeningOrDeletedOnlyLedger(t *testing.T) {
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)

	hRemote := newHarness(t)
	initPairedTestEnv(t, hRemote, srv)

	stRemote := openTestStore(t, filepath.Join(hRemote.dir, "test.db"))
	cash := rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: rules.HomeCurrency, Icon: "wallet", SortOrder: 1}
	customSub := rules.Subcategory{ID: "custom-bento", CategoryID: "food", Kind: rules.KindExpense, Name: "便當專區", Icon: "utensils", Swatch: 1, SortOrder: 99}
	_, err := stRemote.Commit(context.Background(), []rules.Change{
		rules.SavePaymentAccount{Account: cash},
		rules.SaveSubcategory{Subcategory: customSub},
		rules.NewTransaction{
			TxID:      rules.OpeningTxID(cash.ID),
			CreatedAt: hRemote.now,
			Entry:     rules.OpeningBalance{Date: "2025-02-01", PaymentAccountID: cash.ID, Amount: 500 * rules.AmountScale},
		},
		rules.NewTransaction{
			TxID:      "to-delete",
			CreatedAt: hRemote.now,
			Entry:     rules.Expense{Date: "2025-02-02", Item: "暫記", SubcategoryID: "lunch", PaymentAccountID: cash.ID, PaymentMethod: rules.MethodCash, Amount: 50 * rules.AmountScale, Currency: rules.HomeCurrency},
		},
	}, hRemote.now, rules.Rates{})
	if err == nil {
		_, err = stRemote.Commit(context.Background(), []rules.Change{rules.DeleteTransaction{TxID: "to-delete"}}, hRemote.now, rules.Rates{})
	}
	_ = stRemote.Close()
	if err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := hRemote.run("sync", "--env", "test"); code != exitOK {
		t.Fatalf("遠端初始 sync 失敗 code=%d stderr=%s", code, errOut)
	}

	hLocal := newHarness(t)
	hLocal.creds = hRemote.creds
	fxDir := t.TempDir()
	csvPath := writeFixtureFile(t, fxDir, "export.csv", []byte(
		"日期,時間,類型,大分類,小分類,細分類,金額,備註\n"+
			"2025-01-15,12:00,支出,飲食,便當,,110,雞腿便當\n",
	))
	mapPath := writeFixtureFile(t, fxDir, "map.json", []byte(
		`{"mappings":[{"kind":"expense","major":"飲食","minor":"便當","detail":"","subcategory_id":"custom-bento"}]}`,
	))

	code, _, errOut := hLocal.run("import", "simple-accounting", "--env", "test", "--file", csvPath, "--map", mapPath)
	if code != exitOK {
		t.Fatalf("拉取遠端自訂子類別與僅含期初／軟刪帳本應成功，code=%d stderr=%s", code, errOut)
	}
	if keys := srv.Keys(); len(keys) != 2 || keys[1] != "snapshots/0000000002.enc" {
		t.Fatalf("應拉取 seq 1 並上傳 seq 2，收到 %v", keys)
	}
	requireSingleBackup(t, hLocal.dir, "test.db.swap.*.bak")
	requireSingleBackup(t, hLocal.dir, "test.db.import.*.bak")
}

func TestImportSimpleAccountingRollsBackAllRowsOnMidBatchErrorAndReportsRowNumber(t *testing.T) {
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	initPairedTestEnv(t, h, srv)

	fxDir := t.TempDir()
	csvPath := writeFixtureFile(t, fxDir, "bad_row.csv", []byte(strings.Join([]string{
		"日期,時間,類型,大分類,小分類,細分類,金額,備註",
		"2025-01-05,08:00,支出,飲食,午餐,,100,正常列一",
		"2025-01-06,09:00,收入,工作,薪水,,500,正常列二",
		"2025-01-07,10:00,支出,壞分類,錯種類,,200,壞掉列三",
	}, "\n")+"\n"))
	mapPath := writeFixtureFile(t, fxDir, "bad_map.json", []byte(`{
  "mappings": [
    {"kind": "expense", "major": "飲食", "minor": "午餐", "detail": "", "subcategory_id": "lunch"},
    {"kind": "income", "major": "工作", "minor": "薪水", "detail": "", "subcategory_id": "salary"},
    {"kind": "expense", "major": "壞分類", "minor": "錯種類", "detail": "", "subcategory_id": "salary"}
  ]
}`))

	code, _, errOut := h.run("import", "simple-accounting", "--env", "test", "--file", csvPath, "--map", mapPath)
	if code == exitOK {
		t.Fatalf("第 4 列子類別種類錯誤應該失敗並回滾")
	}
	if !strings.Contains(errOut, "第 4 列") {
		t.Errorf("stderr 應回報失敗列號「第 4 列」：%q", errOut)
	}
	if strings.Contains(errOut, "壞掉列三") {
		t.Errorf("stderr 不應印出來源 CSV 備註：%q", errOut)
	}
	if len(srv.Keys()) != 0 {
		t.Errorf("失敗回滾後不應上傳快照：%v", srv.Keys())
	}

	st := openTestStore(t, filepath.Join(h.dir, "test.db"))
	defer func() { _ = st.Close() }()

	if n, err := st.LiveTxCount(context.Background()); err != nil || n != 0 {
		t.Errorf("回滾後應維持 0 筆交易，得到 %d（err=%v）", n, err)
	}
	if ver, err := st.LedgerVersion(context.Background()); err != nil || ver != 0 {
		t.Errorf("回滾後 ledger_version 應維持 0，得到 %d（err=%v）", ver, err)
	}
	set, err := st.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(set.PaymentAccounts) != 0 {
		t.Errorf("回滾後不應殘留「簡單記帳」帳戶，得到 %+v", set.PaymentAccounts)
	}
}
