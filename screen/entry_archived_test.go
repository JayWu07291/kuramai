package screen_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func archivedSettings(ids ...string) rules.Settings {
	s := entrySettings()
	for i := range s.PaymentAccounts {
		if slices.Contains(ids, s.PaymentAccounts[i].ID) {
			s.PaymentAccounts[i].Archived = true
		}
	}
	return s
}

func wantReselect(t *testing.T, a *screen.App, message string) {
	t.Helper()
	e := a.EntryState.Entry.Get()
	if _, ok := a.EntrySave(noon(), noSave); ok || e.Change.Get().Error != message {
		t.Errorf("沒有重選付款帳戶就儲存 %v：%q，要 %q", ok, e.Change.Get().Error, message)
	}
}

func TestADefaultAccountArchivedWhileTheEntryIsOpenMustBeChosenAgain(t *testing.T) {
	a := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}})
	e := a.EntryState.Entry.Get()
	press(e, "9", "0")
	e.TypeItem("牛肉麵加蛋")
	e.ChooseMerchant("dintaifung")
	e.ToggleTag("trip")
	e.Note.Set("和同事")
	e.ChooseDate("2026-11-10")

	useSettings(a, archivedSettings("esun"))

	if e.AccountID.Get() != "" || e.Method.Get() != "" {
		t.Errorf("封存後帳戶 %q、付款方式 %q，要清掉", e.AccountID.Get(), e.Method.Get())
	}
	if e.Amount.Display() != "90" || e.Item.Get() != "牛肉麵加蛋" || e.SubcategoryID.Get() != "lunch" || e.MerchantID.Get() != "dintaifung" ||
		!slices.Equal(e.TagIDs.Get(), []string{"trip"}) || e.Note.Get() != "和同事" || e.Date.Get() != "2026-11-10" {
		t.Errorf("封存後其餘輸入沒有保留：金額 %q 品項 %q 子類別 %q 店家 %q 標籤 %v 備註 %q 交易日 %q",
			e.Amount.Display(), e.Item.Get(), e.SubcategoryID.Get(), e.MerchantID.Get(), e.TagIDs.Get(), e.Note.Get(), e.Date.Get())
	}
	useSettings(a, archivedSettings("esun"))
	if e.AccountID.Get() != "" {
		t.Errorf("再讀一次設定後，自動改用 %q", e.AccountID.Get())
	}
	wantReselect(t, a, "必須選擇一個付款帳戶")

	e.ChooseAccount("cash")
	got := saved(t, a).(rules.Expense)
	if got.PaymentAccountID != "cash" || got.PaymentMethod != rules.MethodCash || got.Amount != 90_000 || got.Item != "牛肉麵加蛋" || got.Date != "2026-11-10" {
		t.Errorf("重選後記下 %+v", got)
	}
}

func TestTheDefaultAccountStaysWhenTheSettingsAreReadAgain(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	if e.AccountID.Get() != "cash" {
		t.Fatalf("預設帳戶 %q，要 cash", e.AccountID.Get())
	}
	s := entrySettings()
	s.PaymentAccounts[0].SortOrder, s.PaymentAccounts[1].SortOrder = 2, 1
	useSettings(a, s)
	if e.AccountID.Get() != "cash" {
		t.Errorf("帳戶順序改變後，自動改用 %q", e.AccountID.Get())
	}
}

func TestTheDefaultSubcategoryStaysWhenTheSettingsAreReadAgain(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	before := e.SubcategoryID.Get()
	s := entrySettings()
	for i := range s.Subcategories {
		if s.Subcategories[i].ID == before {
			s.Subcategories[i].SortOrder = 90
		}
	}
	useSettings(a, s)
	if got := e.SubcategoryID.Get(); before == "" || got != before {
		t.Errorf("子類別順序改變後，從 %q 自動改用 %q", before, got)
	}
}

func TestOnlyChoosingAnAccountEndsTheReselection(t *testing.T) {
	for name, act := range map[string]func(e *screen.Entry){
		"切換種類再切回": func(e *screen.Entry) {
			e.ChooseKind(rules.KindIncome)
			e.ChooseKind(rules.KindExpense)
		},
		"選常用品項": func(e *screen.Entry) { e.ChooseItem("牛肉麵") },
		"選店家":   func(e *screen.Entry) { e.ChooseMerchant("bakery") },
	} {
		t.Run(name, func(t *testing.T) {
			a := lunchEntry(t, screen.Preferences{LastExpense: screen.LastUse{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}})
			e := a.EntryState.Entry.Get()
			useSettings(a, archivedSettings("cash"))
			act(e)
			if e.AccountID.Get() != "" {
				t.Errorf("自動改用 %q", e.AccountID.Get())
			}
			e.ChooseAccount("esun")
			if e.AccountID.Get() != "esun" {
				t.Errorf("重選後帳戶 %q，要 esun", e.AccountID.Get())
			}
		})
	}
}

func TestAnArchivedTransferAccountMustBeChosenAgain(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		archived       []string
	}{
		{"轉出", "", "esun", []string{"cash"}},
		{"轉入", "cash", "", []string{"esun"}},
		{"兩邊", "", "", []string{"cash", "esun"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newEntry(t, screen.Preferences{})
			e := a.EntryState.Entry.Get()
			e.ChooseKind(rules.KindTransfer)
			e.ChooseAccount("cash")
			e.ChooseToAccount("esun")
			press(e, "5", "0")
			useSettings(a, archivedSettings(tc.archived...))
			if e.AccountID.Get() != tc.from || e.ToAccountID.Get() != tc.to {
				t.Errorf("封存後轉出 %q 轉入 %q，要 %q 和 %q", e.AccountID.Get(), e.ToAccountID.Get(), tc.from, tc.to)
			}
			if e.Amount.Display() != "50" {
				t.Errorf("金額 %q，要保留 50", e.Amount.Display())
			}
			wantReselect(t, a, "轉出和轉入都必須是付款帳戶")
		})
	}
}

func TestAnArchivedForeignAccountKeepsTheAmountsAndTheirCurrency(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	e.ChooseKind(rules.KindTransfer)
	e.ChooseAccount("cash-jpy")
	e.ChooseToAccount("esun")
	press(e, "1", "0", "0", "0")
	e.ChooseSecond(true)
	press(e, "2", "1", "5")

	useSettings(a, archivedSettings("cash-jpy"))
	if e.AccountID.Get() != "" || e.Amount.Display() != "1,000" || e.Amount.Currency.Get() != "JPY" {
		t.Errorf("封存後轉出 %q，金額 %q %s，要保留 1,000 JPY", e.AccountID.Get(), e.Amount.Display(), e.Amount.Currency.Get())
	}
	if e.Second.Display() != "215" || e.Second.Currency.Get() != "TWD" {
		t.Errorf("換到的金額 %q %s，要保留 215 TWD", e.Second.Display(), e.Second.Currency.Get())
	}
	if e.ActiveBox() != e.Amount || e.SecondActive.Get() {
		t.Error("換到的金額不顯示時，計算機要回到金額")
	}
}

func TestATypedTWDTakenSurvivesChoosingAnotherAccount(t *testing.T) {
	a := yenEPay(t)
	e := a.EntryState.Entry.Get()
	e.ChooseSecond(true)
	press(e, "2", "0", "0")
	s := fxSettings()
	s.PaymentAccounts = append(s.PaymentAccounts, rules.PaymentAccount{ID: "taishin", Name: "台新", Currency: "TWD", Kind: rules.AccountBank, SortOrder: 9})
	for i := range s.PaymentAccounts {
		if s.PaymentAccounts[i].ID == "esun" {
			s.PaymentAccounts[i].Archived = true
		}
	}
	useSettings(a, s)
	if e.AccountID.Get() != "" || e.Second.Display() != "200" || e.Amount.Currency.Get() != "JPY" || e.Amount.Display() != "1,000" {
		t.Errorf("封存後帳戶 %q，金額 %q %s，實際扣款 %q", e.AccountID.Get(), e.Amount.Display(), e.Amount.Currency.Get(), e.Second.Display())
	}
	e.ChooseAccount("taishin")
	e.ChooseMethod(rules.MethodEPay)
	if got := savedEntry(t, a).(rules.Expense); got.PaymentAccountID != "taishin" || got.Amount != 1_000_000 || got.HomeAmount != 200_000 {
		t.Errorf("重選後記下 %+v", got)
	}
}

func TestAnAccountArchivedWhileSendingMustBeChosenAgainAfterTheFailure(t *testing.T) {
	a := newEntry(t, screen.Preferences{})
	e := a.EntryState.Entry.Get()
	press(e, "9")
	e.ChooseAccount("esun")
	sub, ok := a.EntrySave(noon(), noSave)
	if !ok {
		t.Fatal("沒有送出")
	}
	useSettings(a, archivedSettings("esun"))
	a.ChangeSent(sub.ID, &rules.InputError{Code: rules.CodeInvalidPaymentAccount, Message: "必須選擇一個付款帳戶"})
	if e.AccountID.Get() != "" || e.Amount.Display() != "9" || e.Change.Get().Error != "必須選擇一個付款帳戶" {
		t.Errorf("送出失敗後帳戶 %q 金額 %q 錯誤 %q", e.AccountID.Get(), e.Amount.Display(), e.Change.Get().Error)
	}
}
