package ledger

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

const propertySteps = 240

type stepper struct {
	t       *testing.T
	s       *Store
	rnd     *rand.Rand
	step    int
	offline map[string]bool
}

func (p *stepper) date() string {
	day := p.rnd.IntN(61)
	if day < 30 {
		return fmt.Sprintf("2026-11-%02d", day+1)
	}
	return fmt.Sprintf("2026-12-%02d", day-29)
}

func (p *stepper) rates(withOffline bool) rules.Rates {
	r := rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {}}}
	for m, days := range map[int]int{11: 30, 12: 31} {
		for d := 1; d <= days; d++ {
			date := fmt.Sprintf("2026-%02d-%02d", m, d)
			if withOffline && p.offline[date] {
				r.Unavailable = append(r.Unavailable, rules.RateDay{Currency: "JPY", Date: date})
				continue
			}
			r.Market["JPY"][date] = rules.Rate(0.2 + float64(d)/1000)
		}
	}
	return r
}

func (p *stepper) live(match func(rules.TransactionRow) bool) (rules.TransactionRow, bool) {
	rows, err := loadTxs(bg, p.s.db, "deleted_at IS NULL")
	if err != nil {
		p.t.Fatal(err)
	}
	var picked []rules.TransactionRow
	for _, r := range rows {
		if match(r) {
			picked = append(picked, r)
		}
	}
	if len(picked) == 0 {
		return rules.TransactionRow{}, false
	}
	return picked[p.rnd.IntN(len(picked))], true
}

func (p *stepper) change() (rules.Change, bool) {
	id := fmt.Sprintf("tx-%03d", p.step)
	created := at(10 + p.rnd.IntN(p.step+1))
	amount := int64(1+p.rnd.IntN(300)) * k
	newTx := func(e rules.Entry) (rules.Change, bool) {
		return rules.NewTransaction{TxID: id, CreatedAt: created, Entry: e}, true
	}
	twd := []string{"cash", "esun"}[p.rnd.IntN(2)]
	switch p.rnd.IntN(11) {
	case 0:
		return newTx(rules.Expense{Date: p.date(), SubcategoryID: "lunch", PaymentAccountID: twd, PaymentMethod: rules.MethodCash, Amount: amount, Currency: "TWD", TagIDs: []string{"non-essential"}})
	case 1:
		return newTx(rules.Income{Date: p.date(), SubcategoryID: "salary", PaymentAccountID: "esun", Amount: amount, Currency: "TWD"})
	case 2:
		return newTx(rules.Transfer{Date: p.date(), FromAccountID: twd, ToAccountID: map[string]string{"cash": "esun", "esun": "cash"}[twd], Amount: amount})
	case 3:
		return newTx(rules.Expense{Date: p.date(), SubcategoryID: "dinner", PaymentAccountID: "cash-jpy", Amount: amount * 10, Currency: "JPY"})
	case 4:
		return newTx(rules.Transfer{Date: p.date(), FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: amount, ToAmount: amount * 5})
	case 5:
		account := []string{"cash", "esun", "cash-jpy"}[p.rnd.IntN(3)]
		return newTx(rules.CashCount{Date: p.date(), PaymentAccountID: account, ActualAmount: int64(p.rnd.IntN(2000)) * k})
	case 6:
		return newTx(rules.Transfer{Date: p.date(), FromAccountID: "esun", ToAccountID: "broker", Amount: amount})
	case 7:
		return newTx(rules.Transfer{Date: p.date(), FromAccountID: "broker", ToAccountID: "esun", Amount: amount / 2, ToAmount: amount})
	case 8:
		row, ok := p.live(func(r rules.TransactionRow) bool {
			return r.Kind == rules.KindExpense || r.Kind == rules.KindIncome || r.Kind == rules.KindCashCount
		})
		if !ok {
			return nil, false
		}
		currency := rules.HomeCurrency
		if row.AccountID == cashJPY.ID {
			currency = cashJPY.Currency
		}
		e, err := rules.DecodeRow(row, currency)
		if err != nil {
			p.t.Fatal(err)
		}
		switch e := e.(type) {
		case rules.Expense:
			e.Date, e.Amount = p.date(), amount
			return rules.EditTransaction{TxID: row.ID, Entry: e}, true
		case rules.Income:
			e.Date, e.Amount = p.date(), amount
			return rules.EditTransaction{TxID: row.ID, Entry: e}, true
		case rules.CashCount:
			e.Date, e.ActualAmount = p.date(), int64(p.rnd.IntN(2000))*k
			return rules.EditTransaction{TxID: row.ID, Entry: e}, true
		}
	case 9:
		row, ok := p.live(func(r rules.TransactionRow) bool { return r.Kind != rules.KindOpeningBalance })
		if ok {
			return rules.DeleteTransaction{TxID: row.ID}, true
		}
	case 10:
		row, ok := p.live(func(r rules.TransactionRow) bool { return r.PendingFill })
		if ok {
			return rules.FillEstimate{TxID: row.ID}, true
		}
	}
	return nil, false
}

func (p *stepper) check() {
	t := p.t
	t.Helper()
	version, err := p.s.LedgerVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	set, err := p.s.Settings(bg)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := loadTxs(bg, p.s.db, "1 = 1")
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := rules.Replay(version, set, rows)
	if err != nil {
		t.Fatalf("第 %d 步重放失敗：%v", p.step, err)
	}
	if diff := rules.Diff(replayed, rules.NewLedger(version, set).WithTransactions(rows...)); len(diff) > 0 {
		t.Fatalf("第 %d 步存下的交易和重放不同：%v", p.step, diff)
	}
	for _, a := range set.PaymentAccounts {
		got, err := scalar(bg, p.s.db, "SELECT COALESCE(SUM(delta), 0) FROM v_account_ledger WHERE payment_account_id = ?", a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if want := replayed.BookBalance(a.ID); integer(got) != want {
			t.Fatalf("第 %d 步 %s 餘額 SQL 是 %d，重放是 %d", p.step, a.ID, integer(got), want)
		}
	}
	for _, month := range []string{"2026-11", "2026-12"} {
		res, err := p.s.db.Query(bg, `SELECT s.kind, COALESCE(SUM(t.subcat_amount), 0) FROM transactions t
JOIN subcategories s ON s.id = t.subcategory_id
WHERE t.deleted_at IS NULL AND t.date LIKE ? GROUP BY s.kind`, month+"-%")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int64{}
		for _, v := range res.Values {
			got[text(v[0])] = integer(v[1])
		}
		exp, inc := replayed.MonthTotals(month)
		if got["expense"] != exp || got["income"] != inc {
			t.Fatalf("第 %d 步 %s 收支 SQL 是 %v，重放是支出 %d、收入 %d", p.step, month, got, exp, inc)
		}
	}
}

func TestEveryStepMatchesAFullReplay(t *testing.T) {
	s, _ := newStore(t)
	p := &stepper{t: t, s: s, rnd: rand.New(rand.NewPCG(420, 416)), offline: map[string]bool{}}
	for _, d := range []string{"2026-11-07", "2026-11-20", "2026-12-05", "2026-12-24"} {
		p.offline[d] = true
	}
	written := 0
	kinds := map[string]int{}
	for p.step = 1; p.step <= propertySteps; p.step++ {
		c, ok := p.change()
		if !ok {
			continue
		}
		before, _ := s.LedgerVersion(bg)
		_, fill := c.(rules.FillEstimate)
		_, err := s.Commit(bg, []rules.Change{c}, at(10+p.step), p.rates(!fill))
		after, _ := s.LedgerVersion(bg)
		switch {
		case err == nil && after == before+1:
			written++
			kinds[changeLabel(c)]++
		case err != nil && after == before:
		default:
			t.Fatalf("第 %d 步 %T：錯誤 %v，版本 %d → %d", p.step, c, err, before, after)
		}
		p.check()
	}
	if written < propertySteps/2 {
		t.Errorf("只寫入 %d 步，要至少 %d 步才算混合操作", written, propertySteps/2)
	}
	for _, label := range []string{"new", "edit", "delete", "fill", "count", "sale"} {
		if kinds[label] == 0 {
			t.Errorf("沒有成功寫入任何 %s，混合操作不完整：%v", label, kinds)
		}
	}
	t.Logf("寫入 %d 步：%v", written, kinds)
}

func changeLabel(c rules.Change) string {
	switch c := c.(type) {
	case rules.NewTransaction:
		switch e := c.Entry.(type) {
		case rules.CashCount:
			return "count"
		case rules.Transfer:
			if e.FromAccountID == "broker" {
				return "sale"
			}
		}
		return "new"
	case rules.EditTransaction:
		return "edit"
	case rules.DeleteTransaction:
		return "delete"
	case rules.FillEstimate:
		return "fill"
	}
	return "other"
}
