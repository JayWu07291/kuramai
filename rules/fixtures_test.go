package rules_test

import (
	"errors"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

var (
	twdCash = rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true}
	twdBank = rules.PaymentAccount{ID: "esun", Name: "玉山", Currency: "TWD", IsCash: false}
	post    = rules.PaymentAccount{ID: "post", Name: "郵局", Currency: "TWD", IsCash: false}
	jpyCash = rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true}
	jpyBank = rules.PaymentAccount{ID: "esun-jpy", Name: "玉山日圓活存", Currency: "JPY", IsCash: false}
	usdCash = rules.PaymentAccount{ID: "cash-usd", Name: "現金（USD）", Currency: "USD", IsCash: true}
)

type posting struct {
	account, subcategory string
	amount               int64
}

func assertPostings(t *testing.T, commit rules.Commit, txID string, want []posting) {
	t.Helper()
	var got []posting
	var sum int64
	for _, p := range commit.Rows.Postings {
		if p.TxID != txID {
			continue
		}
		g := posting{amount: p.Amount}
		if p.PaymentAccountID != nil {
			g.account = *p.PaymentAccountID
		}
		if p.SubcategoryID != nil {
			g.subcategory = *p.SubcategoryID
		}
		got = append(got, g)
		sum += p.Amount
	}
	if sum != 0 {
		t.Errorf("分錄加總是 %d，要 0", sum)
	}
	if len(got) != len(want) {
		t.Fatalf("分錄是 %+v，要 %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("分錄是 %+v，要 %+v", got, want)
			return
		}
	}
}

func expense(date, subcategory, account string, amount int64) rules.Expense {
	return rules.Expense{
		Date: date, Item: "支出", SubcategoryID: subcategory, PaymentAccountID: account,
		Amount: amount, Currency: rules.HomeCurrency,
	}
}

var now = time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)

func testSettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{twdCash, twdBank, post, jpyCash, jpyBank, usdCash},
		Subcategories: []rules.Subcategory{
			{ID: "breakfast", Kind: rules.KindExpense},
			{ID: "lunch", Kind: rules.KindExpense},
			{ID: "dinner", Kind: rules.KindExpense},
			{ID: "salary", Kind: rules.KindIncome},
			{ID: "dividend", Kind: rules.KindIncome},
		},
	}
}

func ledgerOf(t *testing.T, s rules.Settings) rules.Ledger {
	t.Helper()
	l := rules.NewLedger(0, s)
	var err error
	for _, c := range rules.Currencies {
		if c == rules.HomeCurrency {
			continue
		}
		if l, err = l.WithCurrency(0, c, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range s.PaymentAccounts {
		if l, err = l.WithAccount(0, a.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func emptyLedger(t *testing.T) rules.Ledger {
	t.Helper()
	return ledgerOf(t, testSettings())
}

func send(t *testing.T, l rules.Ledger, changes ...rules.Change) (rules.Commit, rules.Ledger) {
	t.Helper()
	return sendInput(t, l, rules.AssembleInput{Changes: changes, Now: now, Actor: "iphone"})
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
	var optional []rules.MissingItem
	for _, it := range missing.Items {
		if it.Kind == rules.MissingMarketRate && !it.Required {
			optional = append(optional, it)
		}
	}
	if len(optional) == 0 {
		return c, err
	}
	return l.Assemble(withUnavailable(in, optional))
}

func withUnavailable(in rules.AssembleInput, items []rules.MissingItem) rules.AssembleInput {
	in.Rates.Unavailable = append([]rules.RateDay{}, in.Rates.Unavailable...)
	for _, it := range items {
		if it.Kind != rules.MissingMarketRate {
			continue
		}
		in.Rates.Unavailable = append(in.Rates.Unavailable, rules.RateDay{Currency: it.ID, Date: it.Date})
	}
	return in
}

type request struct {
	s       rules.Settings
	changes []rules.Change
}

func assembleRequest(t *testing.T, r request) (rules.Commit, error) {
	t.Helper()
	return assembleOptional(ledgerOf(t, r.s), savedAt(rules.AssembleInput{Changes: r.changes, Now: now, Actor: "iphone"}))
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
