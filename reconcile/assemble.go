package reconcile

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const costCheckedByLedger = math.MaxInt64 / 4

func (l LedgerState) account(id string) (rules.PaymentAccount, bool) {
	if id == l.Account.ID {
		return l.Account, true
	}
	a, ok := l.Accounts[id]
	return a, ok && a.ID == id
}

func (l LedgerState) digest() string {
	type fact struct {
		ID           string
		CreatedAt    string
		ActualAmount *int64
		TxSnapshot
	}
	facts := []fact{}
	for _, row := range l.Rows {
		if row.DeletedAt == nil && touches(row, l.Account.ID) {
			facts = append(facts, fact{row.ID, row.CreatedAt, row.ActualAmount, snapshotOf(row, l.Account.ID)})
		}
	}
	slices.SortFunc(facts, func(a, b fact) int { return cmp.Compare(a.ID, b.ID) })
	return digestOf(facts)
}

func (l LedgerState) assemble(change rules.Change, target *rules.TransactionRow, now time.Time) (rules.TransactionRow, error) {
	settings := rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{l.Account},
		Subcategories:   []rules.Subcategory{{ID: rules.FxGainLossID}, {ID: rules.InvestGainLossID}},
	}
	for id := range l.Accounts {
		if a, ok := l.account(id); ok && id != l.Account.ID {
			settings.PaymentAccounts = append(settings.PaymentAccounts, a)
		}
	}
	ctx := rules.WriteContext{Targets: map[string]rules.TransactionRow{}, BalancesBefore: map[rules.BalanceKey]int64{}}
	if target != nil {
		ctx.Targets[target.ID] = *target
	}
	var entry rules.Entry
	switch c := change.(type) {
	case rules.NewTransaction:
		entry = c.Entry
	case rules.EditTransaction:
		entry = c.Entry
	}
	var date, merchantID string
	var tagIDs []string
	switch e := entry.(type) {
	case rules.Expense:
		date, merchantID, tagIDs = e.Date, e.MerchantID, e.TagIDs
		settings.Subcategories = append(settings.Subcategories, rules.Subcategory{ID: e.SubcategoryID, Kind: rules.KindExpense})
	case rules.Income:
		date, merchantID, tagIDs = e.Date, e.MerchantID, e.TagIDs
		settings.Subcategories = append(settings.Subcategories, rules.Subcategory{ID: e.SubcategoryID, Kind: rules.KindIncome})
	case rules.Transfer:
		date, tagIDs = e.Date, e.TagIDs
		ctx.BalancesBefore[rules.BalanceKey{AccountID: e.FromAccountID, Date: e.Date}] = costCheckedByLedger
		if target != nil {
			ctx.BalancesBefore[rules.BalanceKey{AccountID: e.FromAccountID, Date: e.Date, ExcludeTxID: target.ID}] = costCheckedByLedger
		}
	default:
		return rules.TransactionRow{}, errors.New("只能寫入支出、收入和轉帳")
	}
	settings.Merchants = []rules.Merchant{{ID: merchantID}}
	for _, id := range tagIDs {
		settings.Tags = append(settings.Tags, rules.Tag{ID: id})
	}
	var rates rules.Rates
	for _, currency := range rules.Currencies {
		rates.Unavailable = append(rates.Unavailable, rules.RateDay{Currency: currency, Date: date})
	}
	commit, err := rules.NewLedger(l.Version, settings).Assemble(rules.AssembleInput{Changes: []rules.Change{change}, Now: now, Rates: rates, Ctx: ctx})
	if err != nil {
		return rules.TransactionRow{}, fmt.Errorf("%w：%w", ErrInvalidResolution, err)
	}
	return slices.Concat(commit.Rows.InsertTransactions, commit.Rows.UpdateTransactions)[0], nil
}

type decision struct {
	change   rules.Change
	row      rules.TransactionRow
	target   *TxSnapshot
	expected *TxSnapshot
}

func (m matcher) decide(line SanitizedLine, r Resolution, l LedgerState, settle SettleHome, now time.Time) (decision, error) {
	assumed := false
	if settle == nil {
		settle = func(e rules.Entry, _ int64) (rules.Entry, error) {
			assumed = true
			return e, nil
		}
	}
	var out decision
	var before *rules.TransactionRow
	switch r.Action {
	case ActionIgnore:
		return out, nil
	case ActionAddTx:
		entry, err := r.NewTx.entry(line, l, settle)
		if err != nil {
			return decision{}, err
		}
		out.change = rules.NewTransaction{TxID: r.TxID, Entry: entry, CreatedAt: now}
	case ActionMatch, ActionAdjustAmount, ActionSettleFX:
		row, err := m.checkTarget(line, r)
		if err != nil {
			return decision{}, err
		}
		target := snapshotOf(row, m.accountID)
		out.target = &target
		if r.Action == ActionMatch {
			out.row, out.expected = row, &target
			return out, nil
		}
		entry, err := entryWithAmount(row, l.Account, line.AmountMilli, settle)
		if err != nil {
			return decision{}, err
		}
		before, out.change = &row, rules.EditTransaction{TxID: row.ID, Entry: entry}
	default:
		return decision{}, invalidResolution("不認得的決定")
	}
	var err error
	if out.row, err = l.assemble(out.change, before, now); err != nil {
		return decision{}, err
	}
	expected := snapshotOf(out.row, m.accountID)
	if assumed {
		expected.AccountDelta, expected.IsEstimate, expected.PendingFill = line.AmountMilli, false, false
	}
	if expected.AccountDelta != line.AmountMilli || expected.IsEstimate {
		return decision{}, invalidResolution("寫入後這個付款帳戶的異動和明細金額不同")
	}
	out.expected = &expected
	return out, nil
}

func (m matcher) checkTarget(line SanitizedLine, r Resolution) (rules.TransactionRow, error) {
	row, ok := m.find(r.TxID)
	if !ok {
		return rules.TransactionRow{}, invalidResolution("這個付款帳戶沒有可以配對的這筆交易")
	}
	same := row.DeltaOn(m.accountID) == line.AmountMilli
	switch {
	case r.Action == ActionSettleFX && !row.IsEstimate:
		return rules.TransactionRow{}, invalidResolution("這筆交易不是估算金額")
	case r.Action != ActionSettleFX && row.IsEstimate:
		return rules.TransactionRow{}, invalidResolution("這筆交易是估算金額，要用 settle_fx 換成實際台幣金額")
	case r.Action == ActionMatch && !same:
		return rules.TransactionRow{}, invalidResolution("交易金額和明細不同，要用 adjust_amount 做金額修正")
	case r.Action == ActionAdjustAmount && same:
		return rules.TransactionRow{}, invalidResolution("交易金額已經和明細相同，用 match 就好")
	}
	return row, nil
}
