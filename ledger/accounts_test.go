package ledger

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

func idsOf(list []view.AccountSummary) []string {
	ids := []string{}
	for _, a := range list {
		ids = append(ids, a.Account.ID)
	}
	return ids
}

func TestAccountsAreGroupedIntoFourGroupsAndArchived(t *testing.T) {
	s, _ := newStore(t)
	easy := rules.PaymentAccount{ID: "easy", Name: "悠遊卡", Kind: rules.AccountICCard, Currency: "TWD", SortOrder: 1}
	suica := rules.PaymentAccount{ID: "suica", Name: "Suica", Kind: rules.AccountICCard, Currency: "JPY", SortOrder: 2}
	old := rules.PaymentAccount{ID: "old", Name: "舊帳戶", Kind: rules.AccountBank, Currency: "TWD"}
	mustCommit(t, s, at(1), rules.Rates{}, rules.SavePaymentAccount{Account: easy}, rules.SavePaymentAccount{Account: suica}, rules.SavePaymentAccount{Account: old})
	old.Archived = true
	mustCommit(t, s, at(2), rules.Rates{}, rules.SavePaymentAccount{Account: old})
	mustCommit(t, s, at(3), rules.Rates{},
		spend("a", "2026-11-02", "cash", 120*k, at(3)),
		rules.NewTransaction{TxID: "buy", CreatedAt: at(4), Entry: rules.Transfer{Date: "2026-11-03", FromAccountID: "esun", ToAccountID: "broker", Amount: 300 * k}},
	)
	got, err := s.Accounts(bg)
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string][2][]string{
		"現金和銀行": {idsOf(got.CashAndBank), {"cash", "esun"}},
		"外幣":    {idsOf(got.Foreign), {"cash-jpy"}},
		"電子票證":  {idsOf(got.ICCard), {"easy", "suica"}},
		"投資":    {idsOf(got.Investment), {"broker"}},
		"已封存":   {idsOf(got.Archived), {"old"}},
	}
	for name, g := range groups {
		if !equalStrings(g[0], g[1]) {
			t.Errorf("%s組 %v，要 %v", name, g[0], g[1])
		}
	}
	if b := got.CashAndBank[0]; b.Balance != 880*k || b.OpeningDate != "2026-11-01" {
		t.Errorf("現金餘額 %d、開帳日 %s，要 880、2026-11-01", b.Balance/k, b.OpeningDate)
	}
	if b := got.Investment[0].Balance; b != 1300*k {
		t.Errorf("證券投入成本 %d，要 1300（期初 1000 + 買進 300）", b/k)
	}
}

func TestAccountDetailGroupsByMonthWithTheOpeningRowApart(t *testing.T) {
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("a", "2026-11-02", "cash", 120*k, at(1)),
		rules.NewTransaction{TxID: "in", CreatedAt: at(2), Entry: rules.Transfer{Date: "2026-11-03", FromAccountID: "esun", ToAccountID: "cash", Amount: 50 * k}},
		spend("b", "2026-12-01", "cash", 30*k, at(3)),
		spend("other", "2026-12-02", "esun", 30*k, at(4)),
	)
	got, err := s.AccountDetail(bg, "cash")
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary.Balance != 900*k || got.OpeningRow == nil || got.OpeningRow.Row.OrigAmount != 1000*k {
		t.Fatalf("帳戶頁 餘額 %d、期初 %+v，要餘額 900 與期初 1000", got.Summary.Balance/k, got.OpeningRow)
	}
	if len(got.MonthGroups) != 2 {
		t.Fatalf("月份分組 %d 組，要 2 組", len(got.MonthGroups))
	}
	dec, nov := got.MonthGroups[0], got.MonthGroups[1]
	if dec.Month != "2026-12" || dec.MonthNet != -30*k || len(dec.Transactions) != 1 {
		t.Errorf("12 月 %+v，要月淨變動 -30 與 1 筆", dec)
	}
	if nov.Month != "2026-11" || nov.MonthNet != -70*k || len(nov.Transactions) != 2 || nov.Transactions[0].Row.ID != "in" {
		t.Errorf("11 月 %+v，要月淨變動 -70（不含期初）與轉入在前的 2 筆", nov)
	}
	if _, err := s.AccountDetail(bg, "nope"); err == nil {
		t.Error("不存在的帳戶要回錯誤")
	}
}

func TestAccountBalanceAtCountsUpToTheEndOfTheDayWithoutTheExcludedTransaction(t *testing.T) {
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("a", "2026-11-02", "cash", 100*k, at(1)),
		spend("b", "2026-11-02", "cash", 20*k, at(2)),
		spend("c", "2026-11-03", "cash", 7*k, at(3)),
	)
	for _, c := range []struct {
		date, exclude string
		want          int64
	}{{"2026-11-01", "", 1000 * k}, {"2026-11-02", "", 880 * k}, {"2026-11-02", "b", 900 * k}, {"2026-11-30", "", 873 * k}} {
		got, err := s.AccountBalanceAt(bg, "cash", c.date, c.exclude)
		if err != nil || got != c.want {
			t.Errorf("%s 排除 %q 的餘額 %d（%v），要 %d", c.date, c.exclude, got/k, err, c.want/k)
		}
	}
}

func TestTheBookBalanceOfACountLeavesOutLaterCountsOfItsDay(t *testing.T) {
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("a", "2026-11-02", "cash", 100*k, at(1)),
		count("early", "2026-11-02", "cash", 850*k, at(2)),
		count("late", "2026-11-02", "cash", 800*k, at(3)),
	)
	for _, c := range []struct {
		tx   string
		want int64
	}{{"early", 900 * k}, {"late", 850 * k}, {"", 800 * k}} {
		got, err := s.CountBookBalance(bg, "cash", "2026-11-02", c.tx)
		if err != nil || got != c.want {
			t.Errorf("盤點 %q 的帳上餘額 %d（%v），要 %d", c.tx, got/k, err, c.want/k)
		}
	}
}

func TestTheBookBalanceOfAMovedCountStartsFromTheCountBeforeIt(t *testing.T) {
	s, _ := newStore(t)
	mustCommit(t, s, at(1), rules.Rates{},
		spend("a", "2026-11-02", "cash", 100*k, at(1)),
		count("mon", "2026-11-03", "cash", 850*k, at(2)),
		count("tue", "2026-11-04", "cash", 800*k, at(3)),
		spend("b", "2026-11-04", "cash", 30*k, at(4)),
	)
	got, err := s.CountBookBalance(bg, "cash", "2026-11-05", "mon")
	if err != nil || got != 800*k {
		t.Errorf("移到 11/5 的盤點，帳上餘額 %d（%v），要 11/4 盤點的 800", got/k, err)
	}
	mustCommit(t, s, at(5), rules.Rates{}, rules.EditTransaction{TxID: "mon", Entry: rules.CashCount{Date: "2026-11-05", PaymentAccountID: "cash", ActualAmount: 850 * k}})
	if bal, err := s.AccountBalanceAt(bg, "cash", "2026-11-05", ""); err != nil || bal != 850*k {
		t.Errorf("存檔後 11/5 的餘額 %d（%v），要 850", bal/k, err)
	}
	if bal, err := s.AccountBalanceAt(bg, "cash", "2026-11-04", ""); err != nil || bal != 800*k {
		t.Errorf("存檔後 11/4 的餘額 %d（%v），要 800", bal/k, err)
	}
}
