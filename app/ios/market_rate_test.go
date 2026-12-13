package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func TestAnOfflineEditBeforeAForeignCashCountAsksToGoOnline(t *testing.T) {
	a := newApp(t, t.TempDir())
	a.start()
	a.run.(*testRunner).drain()
	if a.back == nil {
		t.Fatal("帳本沒有打開")
	}
	t.Cleanup(func() { _ = a.back.store.Close() })
	ctx := context.Background()
	commit := func(cs ...rules.Change) error {
		var got error
		a.write(screen.Submission{Changes: cs}, "", func(e error) { got = e })
		a.run.(*testRunner).drain()
		return got
	}
	yen := rules.PaymentAccount{ID: "yen", Name: "日圓現金", Kind: rules.AccountCash, Currency: "JPY", Icon: "wallet", SortOrder: 99}
	if err := commit(rules.SavePaymentAccount{Account: yen},
		rules.NewTransaction{TxID: rules.OpeningTxID("yen"), Entry: rules.OpeningBalance{Date: "2026-11-01", PaymentAccountID: "yen", Amount: 10_000_000}, CreatedAt: noon()}); err != nil {
		t.Fatal(err)
	}
	set, err := a.back.store.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sub := set.Subcategories[0]
	for _, s := range set.Subcategories {
		if s.Kind == rules.KindExpense && !s.IsSystem {
			sub = s
			break
		}
	}
	lunch := rules.Expense{Date: "2026-11-03", Item: "拉麵", SubcategoryID: sub.ID, PaymentAccountID: "yen", PaymentMethod: rules.MethodCash, Amount: 1_000_000, Currency: "JPY"}
	if err := commit(rules.NewTransaction{TxID: "lunch", Entry: lunch, CreatedAt: noon()}); err != nil {
		t.Fatalf("離線記外幣支出：%v", err)
	}
	if err := commit(rules.NewTransaction{TxID: "count", Entry: rules.CashCount{Date: "2026-11-05", PaymentAccountID: "yen", ActualAmount: 8_000_000}, CreatedAt: noon()}); err != nil {
		t.Logf("盤點：%v", err)
	}
	lunch.Amount = 1_500_000
	err = commit(rules.EditTransaction{TxID: "lunch", Entry: lunch})
	var input *rules.InputError
	if !errors.As(err, &input) || input.Code != rules.CodeMarketRateUnavailable || !strings.Contains(input.Message, "連上網路") {
		t.Errorf("離線改盤點前的外幣交易：%v，要提示連上網路補算", err)
	}
}
