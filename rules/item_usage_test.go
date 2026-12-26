package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

var lunchSub = rules.Subcategory{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐"}

var salarySub = rules.Subcategory{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資"}

var usageAccounts = []rules.PaymentAccount{
	{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash, SortOrder: 1},
	{ID: "esun", Name: "玉山", Currency: "TWD", Kind: rules.AccountBank, SortOrder: 2},
	{ID: "taishin", Name: "台新", Currency: "TWD", Kind: rules.AccountBank, SortOrder: 3},
}

func archived(accounts []rules.PaymentAccount, ids ...string) []rules.PaymentAccount {
	out := make([]rules.PaymentAccount, len(accounts))
	copy(out, accounts)
	for i := range out {
		for _, id := range ids {
			if out[i].ID == id {
				out[i].Archived = true
			}
		}
	}
	return out
}

func ptr[T any](v T) *T { return &v }

type use struct {
	item      string
	date      string
	count     int
	createdAt string
	account   string
	method    rules.PaymentMethod
	amount    int64
	currency  string
}

func usageOf(uses ...use) rules.ItemUsage {
	var u rules.ItemUsage
	for _, x := range uses {
		i := rules.ItemUse{Item: x.item, Count: x.count}
		if x.date != "" {
			currency := x.currency
			if currency == "" {
				currency = "TWD"
			}
			account := x.account
			if account == "" {
				account = "esun"
			}
			method := x.method
			if method == "" {
				method = rules.MethodCard
			}
			createdAt := x.createdAt
			if createdAt == "" {
				createdAt = x.date + "T04:00:00Z"
			}
			i.LastDate, i.LastCreatedAt = ptr(x.date), ptr(createdAt)
			i.LastAmount, i.LastCurrency = ptr(x.amount), ptr(currency)
			i.LastPaymentAccountID, i.LastPaymentMethod = ptr(account), ptr(method)
		}
		u.Items = append(u.Items, i)
	}
	return u
}

func itemNames(choices []rules.ItemChoice) []string {
	out := []string{}
	for _, c := range choices {
		out = append(out, c.Item)
	}
	return out
}

func choiceOf(t *testing.T, choices []rules.ItemChoice, item string) rules.ItemChoice {
	t.Helper()
	for _, c := range choices {
		if c.Item == item {
			return c
		}
	}
	t.Fatalf("清單沒有 %s：%v", item, itemNames(choices))
	return rules.ItemChoice{}
}

func assertNames(t *testing.T, got []rules.ItemChoice, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(itemNames(got), want) {
		t.Errorf("品項 = %v，要 %v", itemNames(got), want)
	}
}

func TestItemsUsedLongAgoAreListed(t *testing.T) {
	t.Parallel()
	u := usageOf(use{item: "100 天前", date: "2026-08-04", count: 1})
	got := rules.ItemChoicesOf(u, lunchSub, usageAccounts)
	assertNames(t, got.Items, "100 天前")
}

func TestItemsHaveNoLimit(t *testing.T) {
	t.Parallel()
	var uses []use
	for i, name := range []string{"一", "二", "三", "四", "五", "六"} {
		uses = append(uses, use{item: name, date: "2026-11-10", count: 10 - i})
	}
	got := rules.ItemChoicesOf(usageOf(uses...), lunchSub, usageAccounts)
	assertNames(t, got.Items, "一", "二", "三", "四", "五", "六")
}

func TestItemsWithMoreUsesComeFirst(t *testing.T) {
	t.Parallel()
	u := usageOf(use{item: "便當", date: "2026-11-10", count: 1}, use{item: "牛肉麵", date: "2025-01-01", count: 3})
	got := rules.ItemChoicesOf(u, lunchSub, usageAccounts)
	assertNames(t, got.Items, "牛肉麵", "便當")
}

func TestItemsWithEqualUsesPutTheLaterCreatedFirst(t *testing.T) {
	t.Parallel()
	u := usageOf(
		use{item: "便當", date: "2026-11-10", count: 2, createdAt: "2026-11-10T04:00:00Z"},
		use{item: "牛肉麵", date: "2026-11-01", count: 2, createdAt: "2026-11-11T04:00:00Z"},
	)
	got := rules.ItemChoicesOf(u, lunchSub, usageAccounts)
	assertNames(t, got.Items, "牛肉麵", "便當")
}

func TestTheItemNamedAfterTheSubcategoryIsListed(t *testing.T) {
	t.Parallel()
	u := usageOf(use{item: "午餐", date: "2026-11-10", count: 4}, use{item: "牛肉麵", date: "2026-11-10", count: 1})
	got := rules.ItemChoicesOf(u, lunchSub, usageAccounts)
	assertNames(t, got.Items, "午餐", "牛肉麵")
}

func TestItemChoiceCarriesTheLastAmountAndPayment(t *testing.T) {
	t.Parallel()
	u := usageOf(use{item: "拉麵", date: "2026-11-10", count: 1, account: "esun", method: rules.MethodEPay, amount: 1200, currency: "JPY"})
	got := choiceOf(t, rules.ItemChoicesOf(u, lunchSub, usageAccounts).Items, "拉麵")
	want := rules.ItemChoice{Item: "拉麵", Used: true, Amount: 1200, Currency: "JPY", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}
	if got != want {
		t.Errorf("got %+v，要 %+v", got, want)
	}
}

func TestArchivedLastAccountFallsBackToTheGlobalLastOfTheSameKind(t *testing.T) {
	t.Parallel()
	u := usageOf(use{item: "便當", date: "2026-11-10", count: 1, account: "esun", method: rules.MethodEPay})
	u.LastPayment = rules.LastPayments{
		Expense: &rules.LastPayment{PaymentAccountID: "taishin", PaymentMethod: rules.MethodRemit},
		Income:  &rules.LastPayment{PaymentAccountID: "cash"},
	}
	got := choiceOf(t, rules.ItemChoicesOf(u, lunchSub, archived(usageAccounts, "esun")).Items, "便當")
	if got.PaymentAccountID != "taishin" || got.PaymentMethod != rules.MethodRemit {
		t.Errorf("付款 = %s %s，要 taishin transfer", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestIncomeFallsBackToTheGlobalLastIncomeWithoutMethod(t *testing.T) {
	t.Parallel()
	u := usageOf(use{item: "十一月薪資", date: "2026-11-05", count: 1, account: "esun"})
	u.Items[0].LastPaymentMethod = nil
	u.LastPayment = rules.LastPayments{
		Expense: &rules.LastPayment{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash},
		Income:  &rules.LastPayment{PaymentAccountID: "taishin"},
	}
	got := rules.ItemChoicesOf(u, salarySub, archived(usageAccounts, "esun"))
	c := choiceOf(t, got.Items, "十一月薪資")
	if c.PaymentAccountID != "taishin" || c.PaymentMethod != "" {
		t.Errorf("付款 = %s %q，要 taishin 沒有付款方式", c.PaymentAccountID, c.PaymentMethod)
	}
}

func TestArchivedGlobalAccountFallsBackToTheFirstUnarchivedAccount(t *testing.T) {
	t.Parallel()
	u := usageOf(use{item: "便當", date: "2026-11-10", count: 1, account: "esun", method: rules.MethodCard})
	u.LastPayment.Expense = &rules.LastPayment{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}
	got := rules.ItemChoicesOf(u, lunchSub, archived(usageAccounts, "esun", "cash"))
	c := choiceOf(t, got.Items, "便當")
	if c.PaymentAccountID != "taishin" || c.PaymentMethod != rules.MethodCard {
		t.Errorf("付款 = %s %s，要 taishin card", c.PaymentAccountID, c.PaymentMethod)
	}
	if got.Default != (rules.LastPayment{PaymentAccountID: "taishin", PaymentMethod: rules.MethodCard}) {
		t.Errorf("預設付款 = %+v，要 taishin card", got.Default)
	}
}

func TestDefaultPaymentIsTheGlobalLastOfTheSubcategoryKind(t *testing.T) {
	t.Parallel()
	var u rules.ItemUsage
	u.LastPayment = rules.LastPayments{
		Expense: &rules.LastPayment{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay},
		Income:  &rules.LastPayment{PaymentAccountID: "taishin"},
	}
	if got := rules.ItemChoicesOf(u, lunchSub, usageAccounts).Default; got != *u.LastPayment.Expense {
		t.Errorf("支出的預設付款 = %+v", got)
	}
	if got := rules.ItemChoicesOf(u, salarySub, usageAccounts).Default; got != *u.LastPayment.Income {
		t.Errorf("收入的預設付款 = %+v", got)
	}
}

func TestItemChoiceSkipsInvestmentAccounts(t *testing.T) {
	t.Parallel()
	accounts := append([]rules.PaymentAccount{{ID: "broker", Name: "證券", Currency: "TWD", Kind: rules.AccountInvestment, SortOrder: 0}}, usageAccounts...)
	u := rules.ItemUsage{
		Items:       []rules.ItemUse{{Item: "手續費", Count: 1, LastCreatedAt: ptr("2026-11-01T00:00:00Z"), LastAmount: ptr(int64(100)), LastCurrency: ptr("TWD"), LastPaymentAccountID: ptr("broker")}},
		LastPayment: rules.LastPayments{Expense: &rules.LastPayment{PaymentAccountID: "broker"}},
	}
	got := rules.ItemChoicesOf(u, lunchSub, accounts)
	if got.Default.PaymentAccountID != "cash" || got.Items[0].PaymentAccountID != "cash" {
		t.Errorf("預設 %+v、品項 %+v，要都改用現金", got.Default, got.Items[0])
	}
}
