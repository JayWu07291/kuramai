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
	t.Parallel()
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
	t.Parallel()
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

func TestAccountDetailBucketsInterleavedMonthsInExactOrder(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	empty := rules.PaymentAccount{ID: "empty", Name: "空帳戶", Kind: rules.AccountBank, Currency: "TWD"}
	mustCommit(t, s, at(1), rules.Rates{},
		rules.SavePaymentAccount{Account: empty},
		spend("nov-a", "2026-11-02", "cash", 10*k, at(1)),
		spend("jan-a", "2027-01-10", "cash", 20*k, at(2)),
		spend("dec-a", "2026-12-05", "cash", 30*k, at(3)),
		spend("jan-b", "2027-01-10", "cash", 40*k, at(4)),
		rules.NewTransaction{TxID: "dec-in", CreatedAt: at(5), Entry: rules.Transfer{Date: "2026-12-20", FromAccountID: "esun", ToAccountID: "cash", Amount: 100 * k}},
		spend("feb-a", "2027-02-01", "cash", 5*k, at(6)),
		spend("nov-b", "2026-11-15", "cash", 15*k, at(7)),
		spend("dec-del", "2026-12-25", "cash", 999*k, at(8)),
		spend("other", "2027-03-01", "esun", 50*k, at(9)),
		spend("jan-c", "2027-01-10", "cash", 1*k, at(4)),
	)
	mustCommit(t, s, at(10), rules.Rates{}, rules.DeleteTransaction{TxID: "dec-del"})

	got, err := s.AccountDetail(bg, "cash")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		month string
		net   int64
		ids   []string
	}{
		{"2027-02", -5 * k, []string{"feb-a"}},
		{"2027-01", -61 * k, []string{"jan-c", "jan-b", "jan-a"}},
		{"2026-12", 70 * k, []string{"dec-in", "dec-a"}},
		{"2026-11", -25 * k, []string{"nov-b", "nov-a"}},
	}
	if len(got.MonthGroups) != len(want) {
		t.Fatalf("月份分組 %d 組，要 %d 組", len(got.MonthGroups), len(want))
	}
	for i, w := range want {
		g := got.MonthGroups[i]
		ids := make([]string, len(g.Transactions))
		for j, tx := range g.Transactions {
			ids[j] = tx.Row.ID
		}
		if g.Month != w.month || g.MonthNet != w.net || !equalStrings(ids, w.ids) {
			t.Errorf("第 %d 組得到 (%s, %d, %v)，要 (%s, %d, %v)", i, g.Month, g.MonthNet/k, ids, w.month, w.net/k, w.ids)
		}
	}

	emptyDetail, err := s.AccountDetail(bg, "empty")
	if err != nil {
		t.Fatal(err)
	}
	if len(emptyDetail.MonthGroups) != 0 {
		t.Errorf("無交易帳戶月份分組 %d 組，要 0 組", len(emptyDetail.MonthGroups))
	}
}

func TestAccountBalanceAtCountsUpToTheEndOfTheDayWithoutTheExcludedTransaction(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func TestSameCreatedAtCashCountsTieBreakMatchesReplayAndSQL(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	sameTime := at(2)
	const date = "2026-11-02"
	mustCommit(t, s, sameTime, rules.Rates{},
		count("c-3", date, "cash", 700*k, sameTime),
		spend("s-1", date, "cash", 100*k, sameTime),
		count("c-1", date, "cash", 850*k, sameTime),
		count("c-2", date, "cash", 800*k, sameTime),
	)

	version, err := s.LedgerVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	set, err := s.Settings(bg)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := loadTxs(bg, s.db, "1 = 1")
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := rules.Replay(version, set, rows)
	if err != nil {
		t.Fatal(err)
	}
	replayedRows := replayed.Transactions()
	byID := make(map[string]rules.TransactionRow, len(replayedRows))
	for _, r := range replayedRows {
		byID[r.ID] = r
	}
	if byID["c-1"].CreatedAt != byID["c-2"].CreatedAt || byID["c-2"].CreatedAt != byID["c-3"].CreatedAt || byID["c-1"].CreatedAt != byID["s-1"].CreatedAt {
		t.Fatalf("測試交易的 created_at 不一致：c-1=%q c-2=%q c-3=%q s-1=%q",
			byID["c-1"].CreatedAt, byID["c-2"].CreatedAt, byID["c-3"].CreatedAt, byID["s-1"].CreatedAt)
	}

	src := newSource(s.db)
	for _, c := range []struct {
		id   string
		want int64
	}{
		{"c-1", 900 * k},
		{"c-2", 850 * k},
		{"c-3", 800 * k},
	} {
		row, ok := byID[c.id]
		if !ok || row.ActualAmount == nil {
			t.Fatalf("重放結果缺少盤點 %s 或實際金額", c.id)
		}
		pos := rules.TxPositionOf(row)
		wantReplay := *row.ActualAmount + row.OrigAmount
		wantBefore := bookBefore(replayedRows, "cash", c.id, pos)
		gotCount, err := s.CountBookBalance(bg, "cash", date, c.id)
		if err != nil {
			t.Fatal(err)
		}
		gotSQL, err := src.balance(bg, rules.BalanceKey{AccountID: "cash", Date: date, ExcludeTxID: c.id}, pos)
		if err != nil {
			t.Fatal(err)
		}
		if gotCount != c.want || gotSQL != c.want || wantReplay != c.want || wantBefore != c.want {
			t.Errorf("盤點 %s：CountBookBalance=%d src.balance=%d Replay=%d bookBefore=%d，都要 %d",
				c.id, gotCount/k, gotSQL/k, wantReplay/k, wantBefore/k, c.want/k)
		}
	}

	endPos := rules.DayEndPosition(date)
	gotEndCount, err := s.CountBookBalance(bg, "cash", date, "")
	if err != nil {
		t.Fatal(err)
	}
	gotEndSQL, err := src.balance(bg, rules.BalanceKey{AccountID: "cash", Date: date}, endPos)
	if err != nil {
		t.Fatal(err)
	}
	wantEnd := replayed.BookBalance("cash")
	if gotEndCount != 700*k || gotEndSQL != 700*k || wantEnd != 700*k {
		t.Errorf("日終：CountBookBalance=%d src.balance=%d Replay=%d，都要 700",
			gotEndCount/k, gotEndSQL/k, wantEnd/k)
	}
}
