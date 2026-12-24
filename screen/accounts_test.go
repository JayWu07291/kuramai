package screen_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/ledger/view"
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

func groupedData() view.AccountsData {
	return view.AccountsData{
		CashAndBank: []view.AccountSummary{
			{Account: rules.PaymentAccount{ID: "cash", Name: "現金", Currency: "TWD", Kind: rules.AccountCash, SortOrder: 1}, Balance: 4_165_000},
			{Account: rules.PaymentAccount{ID: "richart", Name: "台新 Richart", Currency: "TWD", Kind: rules.AccountBank, SortOrder: 2}, Balance: 110_883_000},
		},
		Foreign: []view.AccountSummary{
			{Account: rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", Kind: rules.AccountCash, SortOrder: 3}, Balance: 48_900_000},
		},
		ICCard: []view.AccountSummary{
			{Account: rules.PaymentAccount{ID: "suica", Name: "Suica", Currency: "JPY", Kind: rules.AccountICCard, SortOrder: 4}, Balance: 2_000_000},
		},
		Investment: []view.AccountSummary{
			{Account: rules.PaymentAccount{ID: "yuanta", Name: "元大證券", Currency: "TWD", Kind: rules.AccountInvestment, SettlementAccountID: "richart", SortOrder: 5}, Balance: 150_000_000},
		},
		Archived: []view.AccountSummary{
			{Account: rules.PaymentAccount{ID: "old", Name: "舊現金", Currency: "TWD", Kind: rules.AccountCash, Archived: true, SortOrder: 6}},
		},
	}
}

func groupOf(t *testing.T, a *screen.App, label string) screen.AccountGroup {
	t.Helper()
	for _, g := range a.AccountsState.Accounts.Get().Groups {
		if g.Label == label {
			return g
		}
	}
	t.Fatalf("帳戶列表沒有「%s」組：%+v", label, a.AccountsState.Accounts.Get().Groups)
	return screen.AccountGroup{}
}

func TestAccountsShowFourGroupsWithoutATotal(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(groupedData())
	var labels []string
	for _, g := range a.AccountsState.Accounts.Get().Groups {
		labels = append(labels, g.Label)
	}
	if want := []string{"現金和銀行", "外幣", "電子票證", "投資"}; !sameEntry(labels, want) {
		t.Errorf("組 %v，要 %v", labels, want)
	}
	if got := groupOf(t, a, "電子票證").Rows; len(got) != 1 || got[0].ID != "suica" {
		t.Errorf("外幣電子票證要歸在電子票證組：%+v", got)
	}
}

func TestAGroupWithoutAccountsIsLeftOut(t *testing.T) {
	a := accountsApp(t)
	if n := len(a.AccountsState.Accounts.Get().Groups); n != 2 {
		t.Errorf("有 %d 組，要只有現金和銀行、外幣 2 組：%+v", n, a.AccountsState.Accounts.Get().Groups)
	}
}

func TestAHomeCurrencyAccountShowsOnlyItsBalance(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(groupedData())
	want := screen.AccountRow{ID: "richart", Name: "台新 Richart", Kind: rules.AccountBank, Amount: "$110,883"}
	if got := account(t, a, "richart"); got != want {
		t.Errorf("帳戶 %+v，要 %+v", got, want)
	}
}

func TestAForeignAccountShowsItsOriginalBalanceAndTodaysEstimate(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(groupedData())
	if r := account(t, a, "cash-jpy"); r.Amount != "¥48,900" || r.Sub != "" {
		t.Errorf("還沒有今天的匯率：%+v，要只有原幣", r)
	}
	a.SetTodayRate("JPY", 0.2094)
	if r := account(t, a, "cash-jpy"); r.Amount != "¥48,900" || r.Sub != "約 NT$10,240" {
		t.Errorf("有今天的匯率：%+v，要 ¥48,900 和約 NT$10,240", r)
	}
	if r := account(t, a, "suica"); r.Sub != "約 NT$419" {
		t.Errorf("外幣電子票證 %+v，要約 NT$419", r)
	}
}

func TestTodaysRatesThatAreMissingAreAskedForOnce(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(groupedData())
	if got := a.TodayRatesWanted(); !sameEntry(got, []string{"JPY"}) {
		t.Fatalf("要讀的匯率 %v，要 [JPY]", got)
	}
	if got := a.TodayRatesWanted(); len(got) != 0 {
		t.Errorf("第 2 次又要讀 %v", got)
	}
	a.TodayRateFailed("JPY")
	if r := account(t, a, "cash-jpy"); r.Sub != "" {
		t.Errorf("取不到匯率時 %+v，要只有原幣", r)
	}
}

func TestOfflineAppAsksForNoRate(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.CameOnline(false)
	a.SetAccounts(groupedData())
	if got := a.TodayRatesWanted(); len(got) != 0 {
		t.Errorf("離線時要讀 %v", got)
	}
}

func TestAnInvestmentAccountShowsItsCostAndSettlementAccount(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(groupedData())
	want := screen.AccountRow{ID: "yuanta", Name: "元大證券", Kind: rules.AccountInvestment, Amount: "$150,000", Sub: "成本", Note: "交割帳戶 台新 Richart"}
	if got := account(t, a, "yuanta"); got != want {
		t.Errorf("投資帳戶 %+v，要 %+v", got, want)
	}
}

func TestArchivedAccountsAreListedApart(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(groupedData())
	if got := a.AccountsState.Accounts.Get().Archived; len(got) != 1 || got[0].ID != "old" {
		t.Errorf("已封存 %+v", got)
	}
	for _, g := range a.AccountsState.Accounts.Get().Groups {
		for _, r := range g.Rows {
			if r.ID == "old" {
				t.Errorf("已封存的帳戶出現在「%s」組", g.Label)
			}
		}
	}
}

func TestTodaysRatesAreAskedAgainAfterComingBackOnline(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(groupedData())
	a.TodayRatesWanted()
	a.TodayRateFailed("JPY")
	a.CameOnline(false)
	a.CameOnline(true)
	if got := a.TodayRatesWanted(); !sameEntry(got, []string{"JPY"}) {
		t.Errorf("重新連線後要讀 %v，要 [JPY]", got)
	}
}

func TestAnEmptyLedgerHasReadyAccounts(t *testing.T) {
	a := newApp(screen.Preferences{})
	a.SetAccounts(view.AccountsData{})
	if !a.AccountsState.Accounts.Get().Ready {
		t.Error("讀到沒有帳戶的帳本後，帳戶列表還沒準備好")
	}
}
