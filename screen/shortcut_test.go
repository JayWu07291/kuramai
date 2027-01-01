package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func openShortcut(t *testing.T, raw string) *screen.Entry {
	t.Helper()
	a := newApp(screen.Preferences{})
	if !a.OpenShortcut(raw, today) {
		t.Fatalf("%s 沒有打開記一筆", raw)
	}
	useSettings(a, entrySettings())
	return a.EntryState.Entry.Get()
}

type filled struct {
	amount, item, account string
	kind                  rules.Kind
	method                rules.PaymentMethod
}

func filledOf(e *screen.Entry) filled {
	return filled{e.Amount.Display(), e.Item.Get(), e.AccountID.Get(), e.Kind.Get(), e.Method.Get()}
}

func TestAShortcutFillsTheNewEntry(t *testing.T) {
	e := openShortcut(t, "kuramai://new?amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&kind=expense&method=epay")
	if got, want := filledOf(e), (filled{"120", "拉麵", "esun", rules.KindExpense, rules.MethodEPay}); got != want {
		t.Errorf("帶入 %+v，要 %+v", got, want)
	}
}

func TestAShortcutFindsTheAccountByNameOrID(t *testing.T) {
	for _, key := range []string{"%E7%8E%89%E5%B1%B1", "esun"} {
		t.Run(key, func(t *testing.T) {
			if e := openShortcut(t, "kuramai://new?kind=income&account="+key); e.Kind.Get() != rules.KindIncome || e.AccountID.Get() != "esun" {
				t.Errorf("種類 %s，帳戶 %s", e.Kind.Get(), e.AccountID.Get())
			}
		})
	}
}

func TestAShortcutAccountMatchesANameBeforeAnID(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenShortcut("kuramai://new?account=esun", today)
	s := entrySettings()
	s.PaymentAccounts[0].Name = "esun"
	useSettings(a, s)
	if got := a.EntryState.Entry.Get().AccountID.Get(); got != "cash" {
		t.Errorf("帳戶 %s，要名稱是 esun 的 cash", got)
	}
}

func TestAShortcutIgnoresOnlyItsInvalidParameter(t *testing.T) {
	const others = "&item=%E6%8B%89%E9%BA%B5&account=esun&kind=income&method=transfer"
	for name, c := range map[string]struct {
		query string
		want  filled
	}{
		"金額不是數字時不帶入金額":   {"amount=12a" + others, filled{"0", "拉麵", "esun", rules.KindIncome, rules.MethodRemit}},
		"金額是 0 時不帶入金額":   {"amount=0" + others, filled{"0", "拉麵", "esun", rules.KindIncome, rules.MethodRemit}},
		"金額是負數時不帶入金額":    {"amount=-5" + others, filled{"0", "拉麵", "esun", rules.KindIncome, rules.MethodRemit}},
		"金額超過 9 位時不帶入金額": {"amount=1234567890" + others, filled{"0", "拉麵", "esun", rules.KindIncome, rules.MethodRemit}},
		"找不到的帳戶用預設帳戶":    {"amount=120&item=%E6%8B%89%E9%BA%B5&account=nope&kind=income&method=transfer", filled{"120", "拉麵", "cash", rules.KindIncome, rules.MethodCash}},
		"封存的帳戶用預設帳戶":     {"amount=120&item=%E6%8B%89%E9%BA%B5&account=old&kind=income&method=transfer", filled{"120", "拉麵", "cash", rules.KindIncome, rules.MethodCash}},
		"轉帳種類用支出":        {"amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&kind=transfer&method=transfer", filled{"120", "拉麵", "esun", rules.KindExpense, rules.MethodRemit}},
		"不存在的種類用支出":      {"amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&kind=gift&method=transfer", filled{"120", "拉麵", "esun", rules.KindExpense, rules.MethodRemit}},
		"不存在的付款方式用帳戶的預設": {"amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&kind=income&method=bitcoin", filled{"120", "拉麵", "esun", rules.KindIncome, rules.MethodCard}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := filledOf(openShortcut(t, "kuramai://new?"+c.query)); got != c.want {
				t.Errorf("帶入 %+v，要 %+v", got, c.want)
			}
		})
	}
}

func TestAShortcutAmountDropsExtraZerosAndTakesAtMostNineDigits(t *testing.T) {
	for raw, want := range map[string]string{
		"0120":        "120",
		"12.50":       "12.5",
		"120.0":       "120",
		"0.4":         "0.4",
		"1234567.89":  "1,234,567.89",
		"12.":         "0",
		".5":          "0",
		"1234567.891": "0",
	} {
		t.Run(raw, func(t *testing.T) {
			if got := openShortcut(t, "kuramai://new?amount="+raw).Amount.Display(); got != want {
				t.Errorf("金額 %q，要 %q", got, want)
			}
		})
	}
}

func TestAShortcutAccountMissingFromTheCacheIsFoundInTheRead(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenShortcut("kuramai://new?account=esun&method=epay", today)
	cached := entrySettings()
	cached.PaymentAccounts = cached.PaymentAccounts[:1]
	useSettings(a, cached)
	useSettings(a, entrySettings())
	if a.EntryState.Entry.Get().AccountID.Get() != "esun" || a.EntryState.Entry.Get().Method.Get() != rules.MethodEPay {
		t.Errorf("帳戶 %s，付款方式 %s", a.EntryState.Entry.Get().AccountID.Get(), a.EntryState.Entry.Get().Method.Get())
	}
}

func TestAMerchantKeepsWhatAShortcutFilled(t *testing.T) {
	e := openShortcut(t, "kuramai://new?amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&method=epay")
	e.ChooseMerchant("bakery")
	if got, want := filledOf(e), (filled{"120", "拉麵", "esun", rules.KindExpense, rules.MethodEPay}); got != want || e.SubcategoryID.Get() != "bus" {
		t.Errorf("選店家後 %+v、子類別 %s，要 %+v、bus", got, e.SubcategoryID.Get(), want)
	}
}

func TestArchivingAShortcutAccountKeepsItsAmountItemAndMethod(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenShortcut("kuramai://new?amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&method=epay", today)
	s := entrySettings()
	s.PaymentAccounts = append(s.PaymentAccounts, rules.PaymentAccount{ID: "taishin", Name: "台新", Currency: "TWD", Kind: rules.AccountBank, SortOrder: 9})
	useSettings(a, s)
	s.PaymentAccounts[1].Archived = true
	useSettings(a, s)
	e := a.EntryState.Entry.Get()
	if got, want := filledOf(e), (filled{"120", "拉麵", "", rules.KindExpense, ""}); got != want {
		t.Errorf("封存後 %+v，要 %+v", got, want)
	}
	e.ChooseAccount("taishin")
	if got, want := filledOf(e), (filled{"120", "拉麵", "taishin", rules.KindExpense, rules.MethodEPay}); got != want {
		t.Errorf("重選後 %+v，要 %+v", got, want)
	}
}

func TestAnAccountChosenBeforeTheReadIsKeptOverTheShortcut(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.OpenShortcut("kuramai://new?account=esun", today)
	cached := entrySettings()
	cached.PaymentAccounts = cached.PaymentAccounts[:1]
	useSettings(a, cached)
	a.EntryState.Entry.Get().ChooseAccount("cash")
	useSettings(a, entrySettings())
	if got := a.EntryState.Entry.Get().AccountID.Get(); got != "cash" {
		t.Errorf("帳戶 %s，要自己選的 cash", got)
	}
}

func TestATestAppShortcutFillsTheNewEntry(t *testing.T) {
	if e := openShortcut(t, "kuramai-test://new?amount=35"); e.Amount.Display() != "35" {
		t.Errorf("金額 %q", e.Amount.Display())
	}
}

func TestAURLThatIsNotANewEntryShortcutOpensNoEntry(t *testing.T) {
	for _, raw := range []string{"kuramai://oauth/callback?code=x", "https://example.com/new?amount=1", "kuramai:new"} {
		a := newApp(screen.Preferences{})
		if a.OpenShortcut(raw, today) || a.EntryState.Entry.Get() != nil {
			t.Errorf("%s 打開了記一筆", raw)
		}
	}
}
