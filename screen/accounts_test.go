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
	a.AccountsRead(sampleAccountsData(), nil)
	return a
}

func TestForeignAccountShowsItsOriginalCurrencyBalance(t *testing.T) {
	a := accountsApp(t)
	if r := account(t, a, "cash-jpy"); r.Name != "現金（JPY）" || r.Balance != "JPY 49,000" || r.Orig != "JPY 49,000" {
		t.Errorf("外幣帳戶 %+v", r)
	}
}

func TestHomeCurrencyAccountShowsOnlyItsBalance(t *testing.T) {
	a := accountsApp(t)
	for id, want := range map[string]screen.AccountRow{
		"esun": {ID: "esun", Name: "玉山", Icon: "landmark", Kind: rules.AccountBank, Balance: "TWD -14,500", Opening: "還沒設定期初餘額"},
		"cash": {ID: "cash", Name: "現金", Icon: "wallet", Kind: rules.AccountCash, Balance: "TWD 0", Opening: "期初 TWD 1,000・2026-11-01"},
	} {
		if got := account(t, a, id); got != want {
			t.Errorf("帳戶 %+v，要 %+v", got, want)
		}
	}
}

func TestAnAccountWithoutAReadBalanceShowsADash(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.Open(screen.TabAccounts)
	a.AccountsRead(screen.AccountsData{PaymentAccounts: []rules.PaymentAccount{{ID: "new", Name: "新帳戶", Currency: "TWD"}}}, nil)
	if got := account(t, a, "new").Balance; got != screen.Unknown {
		t.Errorf("餘額 %q", got)
	}
}

func TestAnAccountShowsItsIconOrTheDefaultOfItsKind(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.AccountsRead(screen.AccountsData{PaymentAccounts: []rules.PaymentAccount{
		{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash},
		{ID: "esun", Name: "玉山", Currency: "TWD"},
		{ID: "trip", Name: "旅費", Currency: "TWD", Icon: "plane"},
	}}, nil)
	for id, want := range map[string]string{"cash": "wallet", "esun": "landmark", "trip": "plane"} {
		if got := account(t, a, id).Icon; got != want {
			t.Errorf("%s 的圖示 %q，要 %q", id, got, want)
		}
	}
}
