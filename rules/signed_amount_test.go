package rules_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestRefundPostsOppositeToTheExpense(t *testing.T) {
	commit, _ := send(t, emptyLedger(t), rules.NewTransaction{TxID: "refund", Entry: expense("2026-11-12", "lunch", "cash", -120)})
	assertPostings(t, commit, "refund", []posting{
		{subcategory: "lunch", amount: -120},
		{account: "cash", amount: 120},
	})
}

func TestZeroAmountsOfEveryKindAreSaved(t *testing.T) {
	zero := func(e rules.Entry) rules.Entry {
		switch e := e.(type) {
		case rules.Expense:
			e.Amount = 0
			return e
		case rules.Income:
			e.Amount = 0
			return e
		case rules.Transfer:
			e.Amount = 0
			return e
		}
		return e
	}
	for name, entry := range map[string]rules.Entry{"支出": lunch(), "收入": salary(), "轉帳": withdraw()} {
		t.Run(name, func(t *testing.T) {
			commit, err := assembleRequest(t, newEntry(zero(entry)))
			if err != nil {
				t.Fatalf("0 元的%s要能存，收到 %v", name, err)
			}
			for _, p := range commit.Rows.Postings {
				if p.Amount != 0 {
					t.Errorf("分錄是 %+v，金額要是 0", p)
				}
			}
		})
	}
}

func TestNegativeAmountsOnForeignAccountsAreRejected(t *testing.T) {
	s := fxSettings()
	s.Subcategories = append(s.Subcategories, rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	cases := map[string]rules.Change{
		"外幣支出":     payLunch("tx", "2027-02-01", -1000*yen),
		"外幣收入":     rules.NewTransaction{TxID: "tx", Entry: rules.Income{Date: "2027-02-01", SubcategoryID: "salary", PaymentAccountID: "esun-jpy", Amount: -1000 * yen, Currency: "JPY"}},
		"外幣帳戶間轉帳":  moveYen("tx", "2027-02-01", -1000*yen),
		"兌換換到的外幣":  exchangeInto("tx", "2027-02-01", 290*twd, -1000*yen),
		"兌換轉出的外幣":  rules.NewTransaction{TxID: "tx", Entry: exchangeBack("2027-02-01", -1000*yen, 290*twd)},
		"兌換轉出的台幣":  exchangeInto("tx", "2027-02-01", -290*twd, 1000*yen),
		"兌換換回的台幣":  rules.NewTransaction{TxID: "tx", Entry: exchangeBack("2027-02-01", 1000*yen, -290*twd)},
		"外幣期初原幣金額": openingOf(jpyCash.ID, "2027-01-01", 290*twd, -1000*yen),
		"外幣期初台幣成本": openingOf(jpyCash.ID, "2027-01-01", -290*twd, 1000*yen),
		"外幣現金盤點":   rules.NewTransaction{TxID: "tx", Entry: rules.CashCount{Date: "2027-02-01", PaymentAccountID: jpyCash.ID, ActualAmount: -1000 * yen}},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			_, l := fxSend(t, ledgerOf(t, s), nil, rules.NewTransaction{TxID: "ex", Entry: exchangeIn("2027-01-02", 290*twd, 1000*yen)})
			err := assemble(l, change)
			assertInputError(t, err, rules.CodeNegativeForeignAmount, "")
			if ie := (*rules.InputError)(nil); errors.As(err, &ie) && !strings.HasSuffix(ie.Message, "不能是負數，因為換匯成本沒有負數的算法") {
				t.Errorf("訊息 %q 沒有寫明原因", ie.Message)
			}
		})
	}
}

func TestNegativeTwdTransferPostsLikeTheReversePositiveTransfer(t *testing.T) {
	negative, _ := send(t, emptyLedger(t), rules.NewTransaction{TxID: "tx", Entry: rules.Transfer{Date: "2026-11-08", FromAccountID: "esun", ToAccountID: "cash", Amount: -3000}})
	assertPostings(t, negative, "tx", []posting{
		{account: "cash", amount: -3000},
		{account: "esun", amount: 3000},
	})
}

func TestNegativeTwdCashCountTakesTheUsualDifference(t *testing.T) {
	_, l := send(t, cashLedger(t), newCount("2026-10-20", -200))
	assertLedgerPostings(t, l, countID, []posting{
		{subcategory: rules.UnrecordedCashID, amount: 1200},
		{account: twdCash.ID, amount: -1200},
	})
	if got := bookBalance(t, l, "2026-10-20"); got != -200 {
		t.Errorf("盤點後的帳上餘額是 %d，要實際金額 -200", got)
	}
}

func TestForeignRefundOnATwdCardIsANegativeEstimate(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), jpyOn("2027-01-03", 0.2134), payByCard("refund", "2027-01-03", "JPY", -3000*yen))
	assertFxPostings(t, l, "refund", []fxPosting{
		{subcategory: "lunch", amount: -640_200, orig: -3000 * yen, rate: 0.2134, estimate: true},
		{account: "esun", amount: 640_200, orig: 3000 * yen, rate: 0.2134, estimate: true},
	})
}

func TestForeignRefundByEPayFromATwdBankRecordsTheNegativeActualTwdAmount(t *testing.T) {
	refund := paidByEPay(-220 * twd)
	refund.Amount = -1000 * yen
	_, l := fxSend(t, fxLedger(t), nil, rules.NewTransaction{TxID: "paid", Entry: refund})
	assertFxPostings(t, l, "paid", []fxPosting{
		{subcategory: "lunch", amount: -220 * twd, orig: -1000 * yen, rate: 0.22},
		{account: "esun", amount: 220 * twd},
	})
}
