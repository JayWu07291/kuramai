package seed_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/seed"
)

// today 是測試用的今天：種子資料涵蓋到這天為止的幾個月。
var today = time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)

func defaults(t *testing.T) seed.Defaults {
	t.Helper()
	data, err := os.ReadFile("../api/migrations/0005_default_categories.sql")
	if err != nil {
		t.Fatal(err)
	}
	d, err := seed.ParseDefaults(string(data))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func build(t *testing.T) rules.Commit {
	t.Helper()
	c, err := seed.Build(today, defaults(t))
	if err != nil {
		t.Fatalf("規則套件擋下種子資料：%v", err)
	}
	return c
}

func TestDefaultsAreTheDefaultCategoriesMigration(t *testing.T) {
	d := defaults(t)
	if len(d.Categories) != 13 || len(d.Subcategories) != 34 {
		t.Fatalf("讀到 %d 個主類別、%d 個子類別，要 13 和 34", len(d.Categories), len(d.Subcategories))
	}
	for _, s := range d.Subcategories {
		if s.ID == "salary" && s.Kind != rules.KindIncome {
			t.Errorf("薪資的種類是 %q，要跟著主類別薪水是 income", s.Kind)
		}
		if s.ID == rules.FxGainLossID && !s.IsSystem {
			t.Error("匯兌損益要是系統子類別")
		}
	}
}

func TestSeedPostingsSumToZeroExceptOpeningBalances(t *testing.T) {
	c := build(t)
	kinds := map[string]string{}
	for _, tx := range c.Rows.Transactions {
		kinds[tx.ID] = tx.Kind
	}
	sums := map[string]int64{}
	for _, p := range c.Rows.Postings {
		sums[p.TxID] += p.Amount
	}
	for id, sum := range sums {
		if sum != 0 && kinds[id] != string(rules.KindOpeningBalance) {
			t.Errorf("交易 %s（%s）的分錄加總是 %d，要 0", id, kinds[id], sum)
		}
	}
}

type cell struct{ month, account, subcategory string }

func TestSeedMonthlySummaryIsTheSumOfPostings(t *testing.T) {
	c := build(t)
	months := map[string]string{}
	for _, tx := range c.Rows.Transactions {
		if tx.DeletedAt == nil {
			months[tx.ID] = tx.Date[:7]
		}
	}
	want := map[cell]int64{}
	for _, p := range c.Rows.Postings {
		month, ok := months[p.TxID]
		if !ok {
			continue
		}
		want[cellOf(month, p.PaymentAccountID, p.SubcategoryID)] += p.Amount
	}
	got := map[cell]int64{}
	for _, s := range c.Rows.MonthlySummary {
		got[cellOf(s.Month, s.PaymentAccountID, s.SubcategoryID)] = s.Amount
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%+v 的月彙總是 %d，分錄加總是 %d", k, got[k], v)
		}
	}
	for k, v := range got {
		if want[k] != v {
			t.Errorf("%+v 的月彙總是 %d，分錄加總是 %d", k, v, want[k])
		}
	}
}

func cellOf(month string, account, subcategory *string) cell {
	k := cell{month: month}
	if account != nil {
		k.account = *account
	}
	if subcategory != nil {
		k.subcategory = *subcategory
	}
	return k
}

func TestSeedHasHundredsOfTransactionsUpToToday(t *testing.T) {
	c := build(t)
	if n := len(c.Rows.Transactions); n < 200 || n >= 1000 {
		t.Errorf("種子資料有 %d 筆交易，要數百筆", n)
	}
	for _, tx := range c.Rows.Transactions {
		if tx.Date > today.Format(time.DateOnly) {
			t.Errorf("交易 %s 的交易日 %s 在今天之後", tx.ID, tx.Date)
		}
	}
}

func TestSeedCoversForeignCurrencyExchangeEstimateTransferMerchantAndArchivedCategory(t *testing.T) {
	c := build(t)
	kinds := map[string]string{}
	for _, tx := range c.Rows.Transactions {
		kinds[tx.ID] = tx.Kind
	}
	var foreign, exchange, estimate, pending, transfer, merchant, archivedUsed bool
	for _, tx := range c.Rows.Transactions {
		if tx.MerchantID != nil {
			merchant = true
		}
	}
	archived := map[string]bool{}
	for _, cat := range c.Rows.Categories {
		if cat.Archived {
			archived[cat.ID] = true
		}
	}
	d := defaults(t)
	categoryOf := map[string]string{}
	for _, s := range d.Subcategories {
		categoryOf[s.ID] = s.CategoryID
	}
	for _, p := range c.Rows.Postings {
		kind := kinds[p.TxID]
		switch {
		case p.OrigCurrency != nil && kind == string(rules.KindTransfer):
			exchange = true
		case p.OrigCurrency != nil:
			foreign = true
		case kind == string(rules.KindTransfer):
			transfer = true
		}
		if p.IsEstimate && p.FxRate != nil {
			estimate = true
		}
		if p.IsEstimate && p.FxRate == nil {
			pending = true
		}
		if p.SubcategoryID != nil && archived[categoryOf[*p.SubcategoryID]] {
			archivedUsed = true
		}
	}
	covered := map[string]bool{
		"外幣": foreign, "兌換": exchange, "依市場匯率估算": estimate, "還沒有匯率的估算金額": pending,
		"轉帳": transfer, "店家": merchant && len(c.Rows.Merchants) > 0, "封存的主類別底下有交易": archivedUsed,
	}
	// 每一項是一條規則：種子資料有這種資料。
	for what, ok := range covered {
		t.Run(what, func(t *testing.T) {
			if !ok {
				t.Errorf("種子資料沒有%s", what)
			}
		})
	}
}

// `cf d1 migrations apply` 把 1 個檔案當成 1 次查詢送出，D1 一次查詢最多 100,000 bytes（本機回 SQLITE_TOOBIG）。
func TestSeedSQLFilesFitD1QueryLimit(t *testing.T) {
	files := seed.SQLFiles(build(t))
	if len(files) < 2 {
		t.Fatalf("種子資料只有 %d 個檔案，數百筆交易放不進 1 個", len(files))
	}
	for i, f := range files {
		if len(f) > 100_000 {
			t.Errorf("第 %d 個檔案 %d bytes，超過 D1 的上限", i+1, len(f))
		}
		if !strings.HasSuffix(f, ";\n") {
			t.Errorf("第 %d 個檔案沒有在語句的結尾切開", i+1)
		}
	}
	if !strings.Contains(files[len(files)-1], "UPDATE ledger SET version = 1") {
		t.Error("最後一個檔案要把帳本版本號設成 1：寫入算 1 次送出")
	}
}
