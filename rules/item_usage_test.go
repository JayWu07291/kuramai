package rules_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

const usageToday = "2026-11-12"

var lunchSub = rules.Subcategory{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐"}

var salarySub = rules.Subcategory{ID: "salary", CategoryID: "pay", Kind: rules.KindIncome, Name: "薪資"}

var usageAccounts = []rules.PaymentAccount{
	{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, SortOrder: 1},
	{ID: "esun", Name: "玉山", Currency: "TWD", SortOrder: 2},
	{ID: "taishin", Name: "台新", Currency: "TWD", SortOrder: 3},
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
	hidden    bool
}

func usageOf(uses ...use) rules.ItemUsage {
	var u rules.ItemUsage
	for _, x := range uses {
		i := rules.ItemUse{Item: x.item, Count: x.count, Hidden: x.hidden}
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

func TestUsageSinceIsTheFirstOf90DaysEndingToday(t *testing.T) {
	for today, want := range map[string]string{"2026-11-12": "2026-08-15", "2026-03-01": "2025-12-02", "2024-03-01": "2023-12-03"} {
		if got := rules.UsageSince(today); got != want {
			t.Errorf("UsageSince(%s) = %s，要 %s", today, got, want)
		}
	}
}

func TestFrequentItemsIncludeDay90AndExcludeDay91(t *testing.T) {
	u := usageOf(use{item: "第 90 天", date: "2026-08-15", count: 1}, use{item: "第 91 天", date: "2026-08-14", count: 0})
	got := rules.ItemChoicesOf(u, usageToday, lunchSub, usageAccounts)
	assertNames(t, got.Frequent, "第 90 天")
}

func TestFrequentItemsAreAtMost5(t *testing.T) {
	var uses []use
	for i, name := range []string{"一", "二", "三", "四", "五", "六"} {
		uses = append(uses, use{item: name, date: "2026-11-10", count: 10 - i})
	}
	got := rules.ItemChoicesOf(usageOf(uses...), usageToday, lunchSub, usageAccounts)
	assertNames(t, got.Frequent, "一", "二", "三", "四", "五")
}

func TestFrequentItemsWithMoreUsesComeFirst(t *testing.T) {
	u := usageOf(use{item: "便當", date: "2026-11-10", count: 1}, use{item: "牛肉麵", date: "2026-11-01", count: 3})
	got := rules.ItemChoicesOf(u, usageToday, lunchSub, usageAccounts)
	assertNames(t, got.Frequent, "牛肉麵", "便當")
}

func TestFrequentItemsWithEqualUsesPutTheLaterCreatedFirst(t *testing.T) {
	u := usageOf(
		use{item: "便當", date: "2026-11-10", count: 2, createdAt: "2026-11-10T04:00:00Z"},
		use{item: "牛肉麵", date: "2026-11-01", count: 2, createdAt: "2026-11-11T04:00:00Z"},
	)
	got := rules.ItemChoicesOf(u, usageToday, lunchSub, usageAccounts)
	assertNames(t, got.Frequent, "牛肉麵", "便當")
}

func TestHiddenItemsAndTheSubcategoryNameAreNotFrequent(t *testing.T) {
	u := usageOf(
		use{item: "便當", date: "2026-11-10", count: 5, hidden: true},
		use{item: "午餐", date: "2026-11-10", count: 4},
		use{item: "牛肉麵", date: "2026-11-10", count: 1},
	)
	got := rules.ItemChoicesOf(u, usageToday, lunchSub, usageAccounts)
	assertNames(t, got.Frequent, "牛肉麵")
}

func TestMoreListsEveryItemInFrequentOrderWithUnusedLast(t *testing.T) {
	u := usageOf(
		use{item: "沙拉"},
		use{item: "便當", date: "2026-11-10", count: 5, hidden: true},
		use{item: "舊品項", date: "2026-01-10", count: 0},
		use{item: "午餐", date: "2026-11-10", count: 4},
		use{item: "牛肉麵", date: "2026-11-10", count: 1},
	)
	got := rules.ItemChoicesOf(u, usageToday, lunchSub, usageAccounts)
	assertNames(t, got.More, "便當", "午餐", "牛肉麵", "舊品項", "沙拉")
}

func TestItemChoiceCarriesTheLastAmountAndPayment(t *testing.T) {
	u := usageOf(use{item: "拉麵", date: "2026-11-10", count: 1, account: "esun", method: rules.MethodEPay, amount: 1200, currency: "JPY"})
	got := choiceOf(t, rules.ItemChoicesOf(u, usageToday, lunchSub, usageAccounts).Frequent, "拉麵")
	want := rules.ItemChoice{Item: "拉麵", Used: true, Amount: 1200, Currency: "JPY", PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay}
	if got != want {
		t.Errorf("got %+v，要 %+v", got, want)
	}
}

func TestArchivedLastAccountFallsBackToTheGlobalLastOfTheSameKind(t *testing.T) {
	u := usageOf(use{item: "便當", date: "2026-11-10", count: 1, account: "esun", method: rules.MethodEPay})
	u.LastPayment = rules.LastPayments{
		Expense: &rules.LastPayment{PaymentAccountID: "taishin", PaymentMethod: rules.MethodTransfer},
		Income:  &rules.LastPayment{PaymentAccountID: "cash"},
	}
	got := choiceOf(t, rules.ItemChoicesOf(u, usageToday, lunchSub, archived(usageAccounts, "esun")).Frequent, "便當")
	if got.PaymentAccountID != "taishin" || got.PaymentMethod != rules.MethodTransfer {
		t.Errorf("付款 = %s %s，要 taishin transfer", got.PaymentAccountID, got.PaymentMethod)
	}
}

func TestIncomeFallsBackToTheGlobalLastIncomeWithoutMethod(t *testing.T) {
	u := usageOf(use{item: "十一月薪資", date: "2026-11-05", count: 1, account: "esun"})
	u.Items[0].LastPaymentMethod = nil
	u.LastPayment = rules.LastPayments{
		Expense: &rules.LastPayment{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash},
		Income:  &rules.LastPayment{PaymentAccountID: "taishin"},
	}
	got := rules.ItemChoicesOf(u, usageToday, salarySub, archived(usageAccounts, "esun"))
	c := choiceOf(t, got.Frequent, "十一月薪資")
	if c.PaymentAccountID != "taishin" || c.PaymentMethod != "" {
		t.Errorf("付款 = %s %q，要 taishin 沒有付款方式", c.PaymentAccountID, c.PaymentMethod)
	}
}

func TestArchivedGlobalAccountFallsBackToTheFirstUnarchivedAccount(t *testing.T) {
	u := usageOf(use{item: "便當", date: "2026-11-10", count: 1, account: "esun", method: rules.MethodCard})
	u.LastPayment.Expense = &rules.LastPayment{PaymentAccountID: "cash", PaymentMethod: rules.MethodCash}
	got := rules.ItemChoicesOf(u, usageToday, lunchSub, archived(usageAccounts, "esun", "cash"))
	c := choiceOf(t, got.Frequent, "便當")
	if c.PaymentAccountID != "taishin" || c.PaymentMethod != rules.MethodCard {
		t.Errorf("付款 = %s %s，要 taishin card", c.PaymentAccountID, c.PaymentMethod)
	}
	if got.Default != (rules.LastPayment{PaymentAccountID: "taishin", PaymentMethod: rules.MethodCard}) {
		t.Errorf("預設付款 = %+v，要 taishin card", got.Default)
	}
}

func TestDefaultPaymentIsTheGlobalLastOfTheSubcategoryKind(t *testing.T) {
	var u rules.ItemUsage
	u.LastPayment = rules.LastPayments{
		Expense: &rules.LastPayment{PaymentAccountID: "esun", PaymentMethod: rules.MethodEPay},
		Income:  &rules.LastPayment{PaymentAccountID: "taishin"},
	}
	if got := rules.ItemChoicesOf(u, usageToday, lunchSub, usageAccounts).Default; got != *u.LastPayment.Expense {
		t.Errorf("支出的預設付款 = %+v", got)
	}
	if got := rules.ItemChoicesOf(u, usageToday, salarySub, usageAccounts).Default; got != *u.LastPayment.Income {
		t.Errorf("收入的預設付款 = %+v", got)
	}
}

func TestItemUsageMatchesTheReadExample(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "api-examples", "item-usage-200.json"))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var body struct {
		LedgerVersion int `json:"ledgerVersion"`
		rules.ItemUsage
	}
	if err := dec.Decode(&body); err != nil {
		t.Fatalf("範例無法解析：%v", err)
	}
	want := readExample(t, "item-usage-200.json")
	delete(want, "ledgerVersion")
	assertShape(t, asJSON(t, body.ItemUsage), want)
}
