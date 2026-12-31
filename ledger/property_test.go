package ledger

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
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
	switch p.rnd.IntN(13) {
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
			e.Date, e.Amount, e.SettledHomeAmount = p.date(), amount, nil
			return rules.EditTransaction{TxID: row.ID, Entry: e}, true
		case rules.Income:
			e.Date, e.Amount, e.SettledHomeAmount = p.date(), amount, nil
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
	case 11:
		foreign := (amount - 60*k) * 5
		if p.rnd.IntN(3) == 0 {
			return newTx(rules.Income{Date: p.date(), SubcategoryID: "salary", PaymentAccountID: "esun", Amount: foreign, Currency: "JPY"})
		}
		method := []rules.PaymentMethod{rules.MethodCard, rules.MethodRemit}[p.rnd.IntN(2)]
		return newTx(rules.Expense{Date: p.date(), SubcategoryID: "lunch", PaymentAccountID: "esun", PaymentMethod: method, Amount: foreign, Currency: "JPY"})
	case 12:
		row, ok := p.live(func(r rules.TransactionRow) bool { return r.IsEstimate })
		if ok {
			return p.settle(row, amount-60*k), true
		}
	}
	return nil, false
}

func (p *stepper) settle(row rules.TransactionRow, home int64) rules.Change {
	e, err := rules.DecodeRow(row, rules.HomeCurrency)
	if err != nil {
		p.t.Fatal(err)
	}
	switch settled := e.(type) {
	case rules.Expense:
		settled.SettledHomeAmount = &home
		e = settled
	case rules.Income:
		settled.SettledHomeAmount = &home
		e = settled
	}
	return rules.EditTransaction{TxID: row.ID, Entry: e}
}

func (p *stepper) checkSettled(c rules.EditTransaction) (recounted int) {
	p.t.Helper()
	row := txOf(p.t, p.s, c.TxID)
	settled := settledHomeIn(c.Entry)
	if row.IsEstimate || row.PendingFill || row.SubcatAmount != *settled || row.AccountDelta != rules.Signed(row.Kind, *settled) {
		p.t.Fatalf("第 %d 步核銷 %s 後是 %+v，要實際台幣 %d", p.step, c.TxID, row, *settled)
	}
	counts, err := loadTxs(bg, p.s.db, "kind = 'cash_count' AND updated_at = ?", row.UpdatedAt)
	if err != nil {
		p.t.Fatal(err)
	}
	return len(counts)
}

func settledHomeIn(e rules.Entry) *int64 {
	switch e := e.(type) {
	case rules.Expense:
		return e.SettledHomeAmount
	case rules.Income:
		return e.SettledHomeAmount
	}
	return nil
}

func (p *stepper) check(checkCounts bool, onlyAccount string) {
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
	if checkCounts {
		p.checkCountPreviews(version, set, rows, replayed, onlyAccount)
	}
}

func bookBefore(rows []rules.TransactionRow, accountID, excludeTxID string, at rules.TxPosition) int64 {
	var total int64
	for _, r := range rows {
		if r.DeletedAt == nil && r.ID != excludeTxID && rules.TxPositionOf(r).Before(at) {
			total += r.DeltaOn(accountID)
		}
	}
	return total
}

func (p *stepper) checkCountPreviews(version int64, set rules.Settings, rows []rules.TransactionRow, replayed rules.Ledger, onlyAccount string) {
	t := p.t
	t.Helper()
	replayedRows := replayed.Transactions()
	src := newSource(p.s.db)
	accountDates := map[string]map[string]bool{}
	countDates := map[string]map[string]bool{}
	var counts []rules.TransactionRow
	addDate := func(m map[string]map[string]bool, accountID, date string) {
		if m[accountID] == nil {
			m[accountID] = map[string]bool{}
		}
		m[accountID][date] = true
	}
	for _, r := range replayedRows {
		if r.DeletedAt != nil {
			continue
		}
		addDate(accountDates, r.AccountID, r.Date)
		if r.ToAccountID != nil {
			addDate(accountDates, *r.ToAccountID, r.Date)
		}
		if r.Kind == rules.KindCashCount {
			addDate(countDates, r.AccountID, r.Date)
			counts = append(counts, r)
		}
	}
	for _, a := range set.PaymentAccounts {
		if onlyAccount != "" && a.ID != onlyAccount {
			continue
		}
		for _, date := range slices.Sorted(maps.Keys(accountDates[a.ID])) {
			pos := rules.DayEndPosition(date)
			want := bookBefore(replayedRows, a.ID, "", pos)
			gotSQL, err := src.balance(bg, rules.BalanceKey{AccountID: a.ID, Date: date}, pos)
			if err != nil {
				t.Fatal(err)
			}
			if gotSQL != want {
				t.Fatalf("第 %d 步 %s 在 %s 的寫入 SQL 餘額是 %d，重放是 %d", p.step, a.ID, date, gotSQL, want)
			}
			if a.Kind == rules.AccountInvestment {
				continue
			}
			gotCount, err := p.s.CountBookBalance(bg, a.ID, date, "")
			if err != nil {
				t.Fatal(err)
			}
			if gotCount != want {
				t.Fatalf("第 %d 步 %s 在 %s 的新盤點預覽餘額是 %d，重放是 %d", p.step, a.ID, date, gotCount, want)
			}
		}
	}
	for _, c := range counts {
		if onlyAccount != "" && c.AccountID != onlyAccount {
			continue
		}
		self := rules.TxPositionOf(c)
		want := *c.ActualAmount + c.OrigAmount
		gotCount, err := p.s.CountBookBalance(bg, c.AccountID, c.Date, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		gotSQL, err := src.balance(bg, rules.BalanceKey{AccountID: c.AccountID, Date: c.Date, ExcludeTxID: c.ID}, self)
		if err != nil {
			t.Fatal(err)
		}
		if gotCount != want || gotSQL != want {
			t.Fatalf("第 %d 步盤點 %s 預覽是 %d、寫入 SQL 是 %d，重放是 %d", p.step, c.ID, gotCount, gotSQL, want)
		}
		dates := slices.Sorted(maps.Keys(accountDates[c.AccountID]))
		moveSet := map[string]bool{}
		if len(dates) > 0 {
			moveSet[dates[0]] = true
			moveSet[dates[len(dates)-1]] = true
		}
		for d := range countDates[c.AccountID] {
			moveSet[d] = true
		}
		delete(moveSet, c.Date)
		if len(moveSet) == 0 {
			continue
		}
		without := make([]rules.TransactionRow, 0, len(rows)-1)
		for _, r := range rows {
			if r.ID != c.ID {
				without = append(without, r)
			}
		}
		replayedWithout, err := rules.Replay(version, set, without)
		if err != nil {
			t.Fatalf("第 %d 步排除盤點 %s 重放失敗：%v", p.step, c.ID, err)
		}
		withoutRows := replayedWithout.Transactions()
		for _, moveDate := range slices.Sorted(maps.Keys(moveSet)) {
			targetPos := rules.TxPositionAt(moveDate, rules.KindCashCount, c.CreatedAt, c.ID)
			gotMovedCount, err := p.s.CountBookBalance(bg, c.AccountID, moveDate, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantMoved := bookBefore(withoutRows, c.AccountID, c.ID, targetPos)
			if gotMovedCount != wantMoved {
				t.Fatalf("第 %d 步盤點 %s 移到 %s 預覽是 %d，重放是 %d", p.step, c.ID, moveDate, gotMovedCount, wantMoved)
			}
			edit := []rules.Change{rules.EditTransaction{
				TxID:  c.ID,
				Entry: rules.CashCount{Date: moveDate, PaymentAccountID: c.AccountID, ActualAmount: *c.ActualAmount},
			}}
			wctx, err := src.context(bg, set, edit)
			if err != nil {
				t.Fatalf("第 %d 步盤點 %s 移到 %s 建立寫入上下文失敗：%v", p.step, c.ID, moveDate, err)
			}
			movedCommit, err := rules.NewLedger(version, set).WithTransactions(rows...).Assemble(rules.AssembleInput{
				Changes: edit, Now: at(10 + p.step), Rates: p.rates(false), Ctx: wctx,
			})
			if err != nil {
				t.Fatalf("第 %d 步盤點 %s 移到 %s 組裝寫入失敗：%v", p.step, c.ID, moveDate, err)
			}
			patched := slices.Clone(rows)
			byID := map[string]int{}
			for i, r := range patched {
				byID[r.ID] = i
			}
			foundMoved := false
			var gotMovedBook int64
			for _, u := range movedCommit.Rows.UpdateTransactions {
				if idx, ok := byID[u.ID]; ok {
					patched[idx] = u
				}
				if u.ID == c.ID {
					foundMoved = true
					gotMovedBook = *u.ActualAmount + u.OrigAmount
				}
			}
			if !foundMoved {
				t.Fatalf("第 %d 步盤點 %s 移到 %s 沒有更新原盤點列", p.step, c.ID, moveDate)
			}
			if gotMovedBook != wantMoved {
				t.Fatalf("第 %d 步盤點 %s 移到 %s 寫入 SQL 帳上餘額是 %d，重放是 %d", p.step, c.ID, moveDate, gotMovedBook, wantMoved)
			}
			replayedMoved, err := rules.Replay(version, set, patched)
			if err != nil {
				t.Fatalf("第 %d 步盤點 %s 移到 %s 重放失敗：%v", p.step, c.ID, moveDate, err)
			}
			if diff := rules.Diff(replayedMoved, rules.NewLedger(version, set).WithTransactions(patched...)); len(diff) > 0 {
				t.Fatalf("第 %d 步盤點 %s 移到 %s 寫入結果和重放不同：%v", p.step, c.ID, moveDate, diff)
			}
		}
	}
}

func countCheckScope(c rules.Change, countIDs map[string]bool) (account string, check bool) {
	switch c := c.(type) {
	case rules.NewTransaction:
		if cc, ok := c.Entry.(rules.CashCount); ok {
			return cc.PaymentAccountID, true
		}
	case rules.EditTransaction:
		if cc, ok := c.Entry.(rules.CashCount); ok {
			return cc.PaymentAccountID, true
		}
		if countIDs[c.TxID] {
			return "", true
		}
	case rules.DeleteTransaction:
		if countIDs[c.TxID] {
			return "", true
		}
	}
	return "", false
}

func TestEveryStepMatchesAFullReplay(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	p := &stepper{t: t, s: s, rnd: rand.New(rand.NewPCG(420, 416)), offline: map[string]bool{}}
	for _, d := range []string{"2026-11-07", "2026-11-20", "2026-12-05", "2026-12-24"} {
		p.offline[d] = true
	}
	written := 0
	kinds := map[string]int{}
	countIDs := map[string]bool{}
	lastFullCountCheck := -1
	for p.step = 1; p.step <= propertySteps; p.step++ {
		c, ok := p.change()
		if !ok {
			continue
		}
		before, _ := s.LedgerVersion(bg)
		_, fill := c.(rules.FillEstimate)
		_, err := s.Commit(bg, []rules.Change{c}, at(10+p.step), p.rates(!fill))
		after, _ := s.LedgerVersion(bg)
		checkCounts := false
		onlyAccount := ""
		switch {
		case err == nil && after == before+1:
			written++
			kinds[changeLabel(c)]++
			if edit, ok := c.(rules.EditTransaction); ok && settledHomeIn(edit.Entry) != nil {
				kinds["settle-recount"] += p.checkSettled(edit)
			}
			if nt, ok := c.(rules.NewTransaction); ok {
				if _, isCount := nt.Entry.(rules.CashCount); isCount {
					countIDs[nt.TxID] = true
				}
			}
			if written%80 == 0 {
				checkCounts = true
				lastFullCountCheck = written
			} else if acct, hit := countCheckScope(c, countIDs); hit {
				checkCounts = true
				onlyAccount = acct
				if acct == "" {
					lastFullCountCheck = written
				}
			}
		case err != nil && after == before:
		default:
			t.Fatalf("第 %d 步 %T：錯誤 %v，版本 %d → %d", p.step, c, err, before, after)
		}
		p.check(checkCounts, onlyAccount)
	}
	if lastFullCountCheck != written {
		p.check(true, "")
	}
	if written < propertySteps/2 {
		t.Errorf("只寫入 %d 步，要至少 %d 步才算混合操作", written, propertySteps/2)
	}
	for _, label := range []string{"new", "edit", "delete", "fill", "count", "sale", "settle", "settle-recount"} {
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
		if settledHomeIn(c.Entry) != nil {
			return "settle"
		}
		return "edit"
	case rules.DeleteTransaction:
		return "delete"
	case rules.FillEstimate:
		return "fill"
	}
	return "other"
}
