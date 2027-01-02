package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/sync/r2fake"
)

func TestImportPreparedPreviewAndPrivacy(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	fxDir := t.TempDir()

	secretItem := "超機密品項OMEGA"
	secretNote := "超機密備註SIGMA"
	body := `{
  "version": 1,
  "subcategories": [
    {"id": "resale", "category_id": "trade", "kind": "income", "name": "二手代購", "icon": "hand-coins", "swatch": 7}
  ],
  "merchants": [
    {"id": "seven", "name": "7-11"},
    {"id": "jifa", "name": "吉發藥局"}
  ],
  "tags": [
    {"id": "travel", "name": "旅遊"}
  ],
  "transactions": [
    {"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 120, "item": "", "merchant_id": "seven", "tag_ids": ["non-essential"], "note": "` + secretNote + `"},
    {"date": "2025-01-06", "kind": "expense", "subcategory_id": "medicine", "amount": 90, "item": "` + secretItem + `", "merchant_id": "jifa", "tag_ids": ["travel"]},
    {"date": "2025-01-07", "kind": "income", "subcategory_id": "resale", "amount": 500, "item": "舊鍵盤"}
  ]
}`
	path := writeFixtureFile(t, fxDir, "prepared.json", []byte(body))

	code, out, errOut := h.run("import", "--env", "test", "prepared", "--file", path, "--preview")
	if code != exitOK {
		t.Fatalf("preview 失敗 code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	combined := out + "\n" + errOut
	for _, secret := range []string{secretItem, secretNote} {
		if strings.Contains(combined, secret) {
			t.Fatalf("預覽輸出洩漏品項或備註 %q：\n%s", secret, combined)
		}
	}
	for _, want := range []string{"3", "2025-01-05", "2025-01-07", "210", "500", "-290", "子類別 1", "店家 2", "標籤 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("預覽輸出缺少 %q：\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(h.dir, "test.db")); !os.IsNotExist(err) {
		t.Errorf("--preview 不應建立本機 test.db")
	}
}

func TestImportPreparedPreviewRejectsInvalidRulesAndSchema(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "unknown field in transaction reports row",
			body: `{"version": 1, "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100, "merchantId": "seven"}]}`,
			want: "transactions[1]",
		},
		{
			name: "wrong type in transaction reports row",
			body: `{"version": 1, "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100}, {"date": "2025-01-06", "kind": "expense", "subcategory_id": "lunch", "amount": 100, "tag_ids": "non-essential"}]}`,
			want: "transactions[2]",
		},
		{
			name: "bad version",
			body: `{"version": 2, "transactions": []}`,
			want: "不支援的匯入檔版本",
		},
		{
			name: "unknown merchant",
			body: `{"version": 1, "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100, "merchant_id": "missing"}]}`,
			want: "找不到店家",
		},
		{
			name: "unknown tag",
			body: `{"version": 1, "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100, "tag_ids": ["nope"]}]}`,
			want: "找不到標籤",
		},
		{
			name: "empty tag id rejected",
			body: `{"version": 1, "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100, "tag_ids": [""]}]}`,
			want: "包含空白標籤 ID",
		},
		{
			name: "overflowing expense total rejected",
			body: `{"version": 1, "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 5000000000000000}, {"date": "2025-01-06", "kind": "expense", "subcategory_id": "lunch", "amount": 5000000000000000}]}`,
			want: "支出合計超出範圍",
		},
		{
			name: "invalid utf-8 rejected",
			body: "{\"version\": 1, \"transactions\": [{\"date\": \"2025-01-05\", \"kind\": \"expense\", \"subcategory_id\": \"lunch\", \"amount\": 100, \"item\": \"\xff\"}]}",
			want: "不是有效的 UTF-8 編碼",
		},
		{
			name: "existing subcategory invalid icon rejected",
			body: `{"version": 1, "subcategories": [{"id": "lunch", "category_id": "food", "kind": "expense", "name": "午餐", "icon": "bogus-icon", "swatch": 1}], "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100}]}`,
			want: "圖示無效",
		},
		{
			name: "existing subcategory swatch mismatch rejected",
			body: `{"version": 1, "subcategories": [{"id": "lunch", "category_id": "food", "kind": "expense", "name": "午餐", "icon": "utensils", "swatch": 9}], "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100}]}`,
			want: "與帳本既有子類別設定衝突",
		},
		{
			name: "existing tag name mismatch rejected",
			body: `{"version": 1, "tags": [{"id": "non-essential", "name": "改名衝突"}], "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100, "tag_ids": ["non-essential"]}]}`,
			want: "與帳本既有標籤名稱衝突",
		},
		{
			name: "invalid icon caught by rules dry-run",
			body: `{"version": 1, "subcategories": [{"id": "bad", "category_id": "living", "kind": "expense", "name": "測試", "icon": "not-an-icon", "swatch": 1}], "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "bad", "amount": 100}]}`,
			want: "subcategories[0] (bad)",
		},
		{
			name: "duplicate merchant name caught by rules dry-run",
			body: `{"version": 1, "merchants": [{"id": "m1", "name": "7-11"}, {"id": "m2", "name": "7-11"}], "transactions": [{"date": "2025-01-05", "kind": "expense", "subcategory_id": "lunch", "amount": 100, "merchant_id": "m1"}]}`,
			want: "已經有叫「7-11」的店家",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			path := writeFixtureFile(t, t.TempDir(), "bad.json", []byte(tc.body))
			code, _, errOut := h.run("import", "--env", "test", "prepared", "--file", path, "--preview")
			if code == exitOK {
				t.Fatalf("預期失敗卻回傳 exitOK")
			}
			if !strings.Contains(errOut, tc.want) {
				t.Errorf("stderr 缺少 %q：%s", tc.want, errOut)
			}
		})
	}
}

func TestImportPreparedAtomicCommitMerchantsTagsAndZeroBalance(t *testing.T) {
	t.Parallel()
	srv := r2fake.New("kuramai-test", "test-access", time.Now)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	initPairedTestEnv(t, h, srv)

	body := `{
  "version": 1,
  "subcategories": [
    {"id": "resale", "category_id": "trade", "kind": "income", "name": "二手代購", "icon": "hand-coins", "swatch": 7},
    {"id": "shipping", "category_id": "shopping", "kind": "expense", "name": "運費", "icon": "shopping-cart", "swatch": 2}
  ],
  "merchants": [
    {"id": "seven", "name": "7-11"},
    {"id": "jifa", "name": "吉發藥局"}
  ],
  "tags": [
    {"id": "travel", "name": "旅遊"},
    {"id": "proxy", "name": "代購"}
  ],
  "transactions": [
    {"date": "2025-01-10", "kind": "expense", "subcategory_id": "lunch", "amount": 120, "item": "", "merchant_id": "seven", "tag_ids": ["non-essential"]},
    {"date": "2025-01-10", "kind": "expense", "subcategory_id": "medicine", "amount": 90, "item": "佳胃", "merchant_id": "jifa", "note": "常備藥"},
    {"date": "2025-01-11", "kind": "expense", "subcategory_id": "shipping", "amount": 350, "item": "Tenso 空運", "tag_ids": ["proxy", "non-essential"]},
    {"date": "2025-01-11", "kind": "expense", "subcategory_id": "lunch", "amount": -50, "item": "餐點退款", "merchant_id": "seven"},
    {"date": "2025-01-12", "kind": "income", "subcategory_id": "resale", "amount": 200, "item": "舊鍵盤", "tag_ids": ["travel"]}
  ]
}`
	path := writeFixtureFile(t, t.TempDir(), "prepared.json", []byte(body))

	code, out, errOut := h.run("import", "--env", "test", "prepared", "--file", path, "--sync")
	if code != exitOK {
		t.Fatalf("匯入失敗 code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	for _, want := range []string{"已匯入 5 筆交易", "子類別 2、店家 2、標籤 2", "已上傳快照 seq=1"} {
		if !strings.Contains(out, want) {
			t.Errorf("輸出缺少 %q：\n%s", want, out)
		}
	}
	requireSingleBackup(t, h.dir, "test.db.import.*.bak")

	st := openTestStore(t, filepath.Join(h.dir, "test.db"))
	defer func() { _ = st.Close() }()
	ctx := context.Background()

	accts, err := st.Accounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(accts.CashAndBank) != 0 || len(accts.Archived) != 1 {
		t.Fatalf("帳戶分組不符：cashAndBank=%d archived=%d", len(accts.CashAndBank), len(accts.Archived))
	}
	sa := accts.Archived[0]
	if sa.Account.Name != "簡單記帳" || !sa.Account.Archived || sa.Balance != 0 {
		t.Fatalf("簡單記帳帳戶狀態不符：%+v balance=%d", sa.Account, sa.Balance)
	}

	set, err := st.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Merchants) != 2 {
		t.Errorf("預期建立 2 家店家，得到 %d", len(set.Merchants))
	}

	txs, err := st.RecentTransactions(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 5 {
		t.Fatalf("預期 5 筆存活交易，得到 %d", len(txs))
	}
	var foundSeven, foundSevenRefund, foundJifa bool
	for _, tx := range txs {
		if tx.Row.MerchantID != nil && *tx.Row.MerchantID == "seven" && tx.Row.OrigAmount == 120_000 {
			foundSeven = true
			if tx.Row.Item != "午餐" {
				t.Errorf("7-11 空品項應自動填入子類別名「午餐」，得到 %q", tx.Row.Item)
			}
			if len(tx.Row.TagIDs) != 1 || tx.Row.TagIDs[0] != "non-essential" {
				t.Errorf("7-11 標籤不符：%v", tx.Row.TagIDs)
			}
		}
		if tx.Row.MerchantID != nil && *tx.Row.MerchantID == "seven" && tx.Row.OrigAmount == -50_000 {
			foundSevenRefund = true
		}
		if tx.Row.MerchantID != nil && *tx.Row.MerchantID == "jifa" {
			foundJifa = true
			if tx.Row.Item != "佳胃" || tx.Row.Note == nil || *tx.Row.Note != "常備藥" {
				t.Errorf("吉發藥局品項/備註不符：item=%q note=%v", tx.Row.Item, tx.Row.Note)
			}
		}
	}
	if !foundSeven || !foundSevenRefund || !foundJifa {
		t.Errorf("缺少預期的店家交易：foundSeven=%v foundSevenRefund=%v foundJifa=%v", foundSeven, foundSevenRefund, foundJifa)
	}

	keys := srv.Keys()
	if len(keys) != 1 || keys[0] != "snapshots/0000000001.enc" {
		t.Errorf("預期上傳 1 份 R2 快照，得到 %v", keys)
	}

	code2, _, errOut2 := h.run("import", "--env", "test", "prepared", "--file", path)
	if code2 == exitOK || !strings.Contains(errOut2, "帳本已有存活非期初交易") {
		t.Errorf("重複匯入應被拒絕：code=%d stderr=%q", code2, errOut2)
	}
}
