package rules_test

import (
	"errors"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

var (
	twdCash  = rules.PaymentAccount{ID: "cash", Name: "現金", Kind: rules.AccountCash, Currency: "TWD"}
	twdBank  = rules.PaymentAccount{ID: "esun", Name: "玉山", Kind: rules.AccountBank, Currency: "TWD"}
	post     = rules.PaymentAccount{ID: "post", Name: "郵局", Kind: rules.AccountBank, Currency: "TWD"}
	jpyCash  = rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Kind: rules.AccountCash, Currency: "JPY"}
	jpyBank  = rules.PaymentAccount{ID: "esun-jpy", Name: "玉山日圓活存", Kind: rules.AccountBank, Currency: "JPY"}
	usdCash  = rules.PaymentAccount{ID: "cash-usd", Name: "現金（USD）", Kind: rules.AccountCash, Currency: "USD"}
	easyCard = rules.PaymentAccount{ID: "easycard", Name: "悠遊卡", Kind: rules.AccountICCard, Currency: "TWD"}
	broker   = rules.PaymentAccount{ID: "broker", Name: "證券", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "esun"}
)

const yen = rules.AmountScale

func expense(date, subcategory, account string, amount int64) rules.Expense {
	return rules.Expense{
		Date: date, Item: "支出", SubcategoryID: subcategory, PaymentAccountID: account,
		Amount: amount, Currency: rules.HomeCurrency,
	}
}

var now = time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)

func testSettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{twdCash, twdBank, post, jpyCash, jpyBank, usdCash, easyCard, broker},
		Subcategories: []rules.Subcategory{
			{ID: "breakfast", Kind: rules.KindExpense},
			{ID: "lunch", Kind: rules.KindExpense},
			{ID: "dinner", Kind: rules.KindExpense},
			{ID: "salary", Kind: rules.KindIncome},
			{ID: "dividend", Kind: rules.KindIncome},
			{ID: rules.FxGainLossID, Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true},
			{ID: rules.UnrecordedExpenseID, Kind: rules.KindExpense, Name: "未記錄的支出", IsSystem: true},
			{ID: rules.InvestGainLossID, Kind: rules.KindIncome, Name: "投資損益", IsSystem: true},
		},
	}
}

func ledgerOf(t *testing.T, s rules.Settings) rules.Ledger {
	t.Helper()
	return rules.NewLedger(0, s)
}

func emptyLedger(t *testing.T) rules.Ledger {
	t.Helper()
	return ledgerOf(t, testSettings())
}

func send(t *testing.T, l rules.Ledger, changes ...rules.Change) (rules.Commit, rules.Ledger) {
	t.Helper()
	return sendInput(t, l, rules.AssembleInput{Changes: changes, Now: now})
}

func sendInput(t *testing.T, l rules.Ledger, in rules.AssembleInput) (rules.Commit, rules.Ledger) {
	t.Helper()
	c, err := assembleOptional(l, savedAt(in))
	if err != nil {
		t.Fatalf("組裝失敗：%v", err)
	}
	return c, l.Apply(c, l.Version()+1)
}

func assembleOptional(l rules.Ledger, in rules.AssembleInput) (rules.Commit, error) {
	c, err := l.Assemble(in)
	var missing *rules.MissingError
	if !errors.As(err, &missing) {
		return c, err
	}
	for _, it := range missing.Items {
		if it.Required {
			return c, err
		}
	}
	in.Rates.Unavailable = append([]rules.RateDay{}, in.Rates.Unavailable...)
	for _, it := range missing.Items {
		in.Rates.Unavailable = append(in.Rates.Unavailable, rules.RateDay{Currency: it.ID, Date: it.Date})
	}
	return l.Assemble(in)
}

type request struct {
	s       rules.Settings
	changes []rules.Change
}

func assembleRequest(t *testing.T, r request) (rules.Commit, error) {
	t.Helper()
	return assembleOptional(ledgerOf(t, r.s), savedAt(rules.AssembleInput{Changes: r.changes, Now: now}))
}

func savedAt(in rules.AssembleInput) rules.AssembleInput {
	changes := make([]rules.Change, len(in.Changes))
	for i, c := range in.Changes {
		if n, ok := c.(rules.NewTransaction); ok && n.CreatedAt.IsZero() {
			n.CreatedAt = in.Now
			c = n
		}
		changes[i] = c
	}
	in.Changes = changes
	return in
}

func rateOn(currency, date string, rate rules.Rate) rules.Rates {
	return rules.Rates{Market: map[string]map[string]rules.Rate{currency: {date: rate}}}
}

func rowOf(t *testing.T, l rules.Ledger, id string) rules.TransactionRow {
	t.Helper()
	r, ok := l.Transaction(id)
	if !ok {
		t.Fatalf("找不到交易 %s", id)
	}
	return r
}

func newTx(id string, e rules.Entry) rules.NewTransaction {
	return rules.NewTransaction{TxID: id, Entry: e}
}

func assemble(l rules.Ledger, changes ...rules.Change) error {
	_, err := assembleOptional(l, savedAt(rules.AssembleInput{Changes: changes, Now: now}))
	return err
}

func sentTransaction(t *testing.T, l rules.Ledger, id string, e rules.Entry) rules.TransactionRow {
	t.Helper()
	_, l = send(t, l, newTx(id, e))
	return rowOf(t, l, id)
}

func decoded(t *testing.T, row rules.TransactionRow) rules.Entry {
	t.Helper()
	e, err := rules.DecodeRow(row, rules.HomeCurrency)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
