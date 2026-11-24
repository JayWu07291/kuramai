package screen_test

import (
	"maps"
	"net/url"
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
	a.EntrySettingsRead(entrySettings(), nil)
	return a.Entry
}

func TestAShortcutFillsTheNewEntry(t *testing.T) {
	e := openShortcut(t, "kuramai://new?amount=120&item=%E6%8B%89%E9%BA%B5&account=esun&kind=expense&method=epay")
	if e.Kind != rules.KindExpense || e.Amount.Expr != "120" || e.Item != "拉麵" || e.AccountID != "esun" || e.Method != rules.MethodEPay {
		t.Errorf("種類 %s，金額 %q，品項 %q，帳戶 %s，付款方式 %s", e.Kind, e.Amount.Expr, e.Item, e.AccountID, e.Method)
	}
}

func TestAShortcutFindsTheAccountByNameOrID(t *testing.T) {
	for _, key := range []string{"%E7%8E%89%E5%B1%B1", "esun"} {
		t.Run(key, func(t *testing.T) {
			if e := openShortcut(t, "kuramai://new?kind=income&account="+key); e.Kind != rules.KindIncome || e.AccountID != "esun" {
				t.Errorf("種類 %s，帳戶 %s", e.Kind, e.AccountID)
			}
		})
	}
}

func TestAShortcutIgnoresOnlyItsInvalidParameter(t *testing.T) {
	valid := map[string]string{"amount": "120", "item": "拉麵", "account": "esun", "kind": "income", "method": "transfer"}
	for name, c := range map[string]struct{ key, value string }{
		"金額不是數字":   {"amount", "12a"},
		"金額是 0":    {"amount", "0"},
		"金額是負數":    {"amount", "-5"},
		"金額超過 9 位": {"amount", "1234567890"},
		"帳戶不存在":    {"account", "不存在"},
		"帳戶已封存":    {"account", "old"},
		"種類是轉帳":    {"kind", "transfer"},
		"種類不存在":    {"kind", "gift"},
		"付款方式不存在":  {"method", "bitcoin"},
	} {
		t.Run(name, func(t *testing.T) {
			q := url.Values{}
			for k, v := range valid {
				q.Set(k, v)
			}
			q.Set(c.key, c.value)
			e := openShortcut(t, "kuramai://new?"+q.Encode())
			want := map[string]string{"amount": "120", "item": "拉麵", "account": "esun", "kind": "income", "method": "transfer"}
			want[c.key] = map[string]string{"amount": "", "account": "cash", "kind": "expense", "method": "card"}[c.key]
			if c.key == "account" {
				want["method"] = "cash"
			}
			got := map[string]string{"amount": e.Amount.Expr, "item": e.Item, "account": e.AccountID, "kind": string(e.Kind), "method": string(e.Method)}
			if !maps.Equal(got, want) {
				t.Errorf("帶入 %v，要 %v", got, want)
			}
		})
	}
}

func TestATestAppShortcutFillsTheNewEntry(t *testing.T) {
	if e := openShortcut(t, "kuramai-test://new?amount=35"); e.Amount.Expr != "35" {
		t.Errorf("金額 %q", e.Amount.Expr)
	}
}

func TestAnOtherURLOpensNoEntry(t *testing.T) {
	for _, raw := range []string{"kuramai://oauth/callback?code=x", "https://example.com/new?amount=1", "kuramai:new"} {
		a := newApp(screen.Preferences{})
		if a.OpenShortcut(raw, today) || a.Entry != nil {
			t.Errorf("%s 打開了記一筆", raw)
		}
	}
}
