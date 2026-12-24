package main

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func paymentApp(t *testing.T) (*app, *appTester) {
	t.Helper()
	a, tt := entryApp(t)
	s := entrySettings()
	s.PaymentAccounts = append(slices.Clone(s.PaymentAccounts), rules.PaymentAccount{ID: "easycard", Name: "悠遊卡", Currency: "TWD", Kind: rules.AccountICCard, SortOrder: 4})
	useSettings(a, s)
	a.state.EntryState.Entry.Peek().ChooseAccount("esun")
	tt.Frame()
	hidePad(t, tt)
	click(t, tt, "付款")
	tt.Frame()
	return a, tt
}

func TestChoosingACashOrICCardAccountGoesBackToTheEntry(t *testing.T) {
	for _, name := range []string{"現金", "悠遊卡"} {
		t.Run(name, func(t *testing.T) {
			a, tt := paymentApp(t)
			click(t, tt, name)
			tt.Frame()
			if a.entry.sheet.Peek() != sheetNone {
				t.Errorf("選 %s 後 sheet %v", name, a.entry.sheet.Peek())
			}
			noTexts(t, tt, "付款帳戶和方式")
			wantTexts(t, tt, name)
		})
	}
}

func TestABankAccountStaysForItsPaymentMethod(t *testing.T) {
	a, tt := paymentApp(t)
	click(t, tt, "現金")
	tt.Frame()
	click(t, tt, "付款")
	tt.Frame()
	click(t, tt, "玉山")
	tt.Frame()
	if a.entry.sheet.Peek() != sheetPayment {
		t.Fatalf("選銀行帳戶後 sheet %v", a.entry.sheet.Peek())
	}
	wantTexts(t, tt, "刷卡", "匯款", "電子支付")
	noTexts(t, tt, "感應")
	click(t, tt, "匯款")
	tt.Frame()
	if a.entry.sheet.Peek() != sheetNone {
		t.Errorf("選匯款後 sheet %v", a.entry.sheet.Peek())
	}
	wantTexts(t, tt, "玉山・匯款")
}

func TestChoosingTheIncomeAccountGoesBackToTheEntry(t *testing.T) {
	a, tt := entryApp(t)
	click(t, tt, "收入")
	tt.Frame()
	hidePad(t, tt)
	click(t, tt, "存入")
	tt.Frame()
	click(t, tt, "玉山")
	tt.Frame()
	if a.entry.sheet.Peek() != sheetNone {
		t.Errorf("選存入帳戶後 sheet %v", a.entry.sheet.Peek())
	}
	wantTexts(t, tt, "玉山")
}
