package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
)

func accountsApp(t *testing.T) *screen.App {
	t.Helper()
	a := newApp(screen.Preferences{})
	a.Open(screen.TabAccounts)
	a.SetAccounts(sampleAccountsData())
	return a
}

func TestForeignAccountShowsItsOriginalCurrencyBalance(t *testing.T) {
	a := accountsApp(t)
	if r := account(t, a, "cash-jpy"); r.Name != "現金（JPY）" || r.Balance != "¥49,000" || r.Orig != "¥49,000" {
		t.Errorf("外幣帳戶 %+v", r)
	}
}

func TestHomeCurrencyAccountShowsOnlyItsBalance(t *testing.T) {
	a := accountsApp(t)
	for id, want := range map[string]screen.AccountRow{
		"esun": {ID: "esun", Name: "玉山", Icon: "landmark", Kind: rules.AccountBank, Balance: "$-14,500", Opening: "還沒設定期初餘額"},
		"cash": {ID: "cash", Name: "現金", Icon: "wallet", Kind: rules.AccountCash, Balance: "$0", Opening: "開帳日 2026-11-01"},
	} {
		if got := account(t, a, id); got != want {
			t.Errorf("帳戶 %+v，要 %+v", got, want)
		}
	}
}

func TestAnAccountShowsItsIconOrTheDefaultOfItsKind(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(summaries(
		rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash},
		rules.PaymentAccount{ID: "esun", Name: "玉山", Currency: "TWD"},
		rules.PaymentAccount{ID: "trip", Name: "旅費", Currency: "TWD", Icon: "plane"},
	))
	for id, want := range map[string]string{"cash": "wallet", "esun": "landmark", "trip": "plane"} {
		if got := account(t, a, id).Icon; got != want {
			t.Errorf("%s 的圖示 %q，要 %q", id, got, want)
		}
	}
}
