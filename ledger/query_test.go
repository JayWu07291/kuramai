package ledger

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

func earn(id, date, account string, amount int64, created time.Time) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, CreatedAt: created, Entry: rules.Income{
		Date: date, SubcategoryID: "salary", PaymentAccountID: account, Amount: amount, Currency: "TWD",
	}}
}

func TestHomeMonthSumsExpenseAndIncomeBySubcategoryKindIncludingCashCountsAndGains(t *testing.T) {
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("lunch-1", "2026-11-02", "cash", 120*k, at(1)),
		earn("pay", "2026-11-03", "esun", 5000*k, at(2)),
		spend("next", "2026-12-01", "esun", 1*k, at(3)),
	)
	mustCommit(t, s, at(4), rules.Rates{}, count("count", "2026-11-04", "cash", 800*k, at(4)))
	mustCommit(t, s, at(5), rules.Rates{}, rules.NewTransaction{TxID: "sell", CreatedAt: at(5), Entry: rules.Transfer{
		Date: "2026-11-05", FromAccountID: "broker", ToAccountID: "esun", Amount: 400 * k, ToAmount: 450 * k,
	}})
	got, err := s.HomeMonth(bg, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if got.Expense != 200*k || got.Income != 5050*k || got.Net != 4850*k || got.MissingSub {
		t.Errorf("月彙總 支出 %d、收入 %d、結餘 %d、缺子類別 %v，要 200、5050、4850、false", got.Expense/k, got.Income/k, got.Net/k, got.MissingSub)
	}
	var days []string
	for _, d := range got.Days {
		days = append(days, d.Date)
	}
	if want := []string{"2026-11-05", "2026-11-04", "2026-11-03", "2026-11-02"}; !equalStrings(days, want) {
		t.Errorf("交易日分組 %v，要 %v（新到舊、不含期初餘額）", days, want)
	}
	if got.Days[3].NetAmount != -120*k || got.Days[2].NetAmount != 5000*k || got.Days[0].NetAmount != 50*k {
		t.Errorf("每日淨額 %d、%d、%d，要 -120、5000、50", got.Days[3].NetAmount/k, got.Days[2].NetAmount/k, got.Days[0].NetAmount/k)
	}
	lunch := got.Days[3].Transactions[0]
	if lunch.Row.ID != "lunch-1" || lunch.SubcategoryName != "午餐" || lunch.CategoryName != "飲食" || lunch.AccountName != "現金" || lunch.Swatch != 1 {
		t.Errorf("交易列 %+v 沒有帶出子類別、主類別、帳戶名稱與色票", lunch)
	}
}

func TestHomeMonthReportsAMissingSubcategory(t *testing.T) {
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{}, spend("a", "2026-11-02", "cash", 120*k, at(1)))
	if _, err := s.db.Execute(bg, "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Execute(bg, "UPDATE transactions SET subcategory_id = 'gone' WHERE id = 'a'"); err != nil {
		t.Fatal(err)
	}
	got, err := s.HomeMonth(bg, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if !got.MissingSub {
		t.Error("交易引用不存在的子類別，MissingSub 要是 true")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
