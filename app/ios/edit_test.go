package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/JayWu07291/kuramai/rates"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/screen"
	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/egoist/mygo/ui"
)

func stored(t *testing.T, e rules.Entry, _ ...string) rules.TransactionRow {
	t.Helper()
	l := rules.NewLedger(0, entrySettings())
	commit, err := l.Assemble(rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: "tx", Entry: e, CreatedAt: noon()}}, Now: noon(),
		Rates: rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {"2026-11-11": 0.21}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tx, _ := l.Apply(commit, 1).Transaction("tx")
	return tx
}

func expense(change func(*rules.Expense)) rules.Expense {
	e := rules.Expense{
		Date: "2026-11-11", Item: "拉麵", SubcategoryID: "lunch", PaymentAccountID: "esun",
		PaymentMethod: rules.MethodEPay, Amount: 240_000, Currency: "TWD",
	}
	if change != nil {
		change(&e)
	}
	return e
}

func transfer(change func(*rules.Transfer)) rules.Transfer {
	e := rules.Transfer{Date: "2026-11-11", Item: "提款", FromAccountID: "esun", ToAccountID: "cash", Amount: 5_000_000}
	if change != nil {
		change(&e)
	}
	return e
}

func editing(t *testing.T, tx rules.TransactionRow, title string) (*app, *appTester) {
	t.Helper()
	a := offlineApp(t)
	useSettings(a, entrySettings())
	a.state.SetHomeMonth(monthOf(tx))
	tt := tester(a)
	click(t, tt, title)
	tt.Frame()
	if _, ok := tt.Find("刪除這筆交易"); !ok {
		t.Fatal("點了交易，沒有打開修改表單")
	}
	return a, tt
}

func TestEditingStartsWithWhatWasRecorded(t *testing.T) {
	for name, c := range map[string]struct {
		entry rules.Entry
		title string
		want  []string
	}{
		"支出": {expense(func(e *rules.Expense) { e.MerchantID = "bakery" }), "麵包店・拉麵", []string{"刪除這筆交易", "$240", "2026/11/11 星期三", "麵包店", "玉山・電子支付"}},
		"收入": {rules.Income{Date: "2026-11-05", Item: "十一月薪資", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 48_000_000, Currency: "TWD"}, "十一月薪資", []string{"刪除這筆交易", "$48,000", "玉山"}},
		"轉帳": {transfer(nil), "提款", []string{"刪除這筆交易", "$5,000", "轉出", "轉入"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, tt := editing(t, stored(t, c.entry), c.title)
			wantTexts(t, tt, c.want...)
		})
	}
}

func kindChoices(tt *appTester) []string {
	var names []string
	for _, i := range tt.AccessAll() {
		if i.Role == ui.RoleTab && !i.Disabled {
			names = append(names, i.Name)
		}
	}
	return names
}

func TestAnEditedTransactionSwitchesOnlyBetweenExpenseAndIncome(t *testing.T) {
	_, tt := editing(t, stored(t, expense(nil)), "拉麵")
	if got := kindChoices(tt); !slices.Equal(got, []string{"支出", "收入"}) {
		t.Errorf("修改支出時的種類 %q", got)
	}
	_, tt = editing(t, stored(t, transfer(nil)), "提款")
	if got := kindChoices(tt); !slices.Equal(got, []string{"轉帳"}) {
		t.Errorf("修改轉帳時的種類 %q", got)
	}
}

func TestEditingTheNoteOfAForeignTransactionKeepsItsAmounts(t *testing.T) {
	tx := stored(t, expense(func(e *rules.Expense) { e.Amount, e.Currency, e.HomeAmount = 1_000_000, "JPY", 220_000 }), "JPY")
	_, tt := editing(t, tx, "拉麵")
	wantTexts(t, tt, "幣別 JPY", "¥1,000", "實際扣款 NT$", "$220")
}

func TestACashCountDoesNotOpenTheEditForm(t *testing.T) {
	_, tt := homeShows(t, oneRow(screen.HomeRow{Title: "現金盤點", Detail: "現金", Amount: shown("差額 0")}))
	_ = tt.Click("現金盤點")
	tt.Frame()
	noTexts(t, tt, "刪除這筆交易")
	wantTexts(t, tt, "月支出")
}

func deleting(t *testing.T) (*app, *appTester) {
	t.Helper()
	a, tt := editing(t, stored(t, expense(nil)), "拉麵")
	tap(t, tt, "刪除這筆交易")
	tt.Frame()
	wantTexts(t, tt, "刪除這筆交易？")
	return a, tt
}

func TestCancellingTheDeleteKeepsTheTransaction(t *testing.T) {
	_, tt := deleting(t)
	click(t, tt, "取消")
	tt.Frame()
	noTexts(t, tt, "刪除這筆交易？")
	wantTexts(t, tt, "刪除這筆交易")
}

func TestConfirmingTheDeleteClosesTheEntry(t *testing.T) {
	_, tt := deleting(t)
	click(t, tt, "刪除")
	tt.Frame()
	noTexts(t, tt, "刪除這筆交易")
	wantTexts(t, tt, "月支出")
}

type storedAmounts struct {
	estimate, subcat, delta int64
	note, date              string
}

func amountsInSQLite(t *testing.T, a *app, id string) storedAmounts {
	t.Helper()
	db, err := sqlite.Open(bg, a.back.dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	res, err := db.Query(bg, "SELECT is_estimate, subcat_amount, account_delta, COALESCE(note, ''), date FROM transactions WHERE id = ?", id)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Values) != 1 {
		t.Fatalf("SQLite 有 %d 筆 %s，要 1 筆", len(res.Values), id)
	}
	v := res.Values[0]
	return storedAmounts{v[0].(int64), v[1].(int64), v[2].(int64), v[3].(string), v[4].(string)}
}

func settledCardApp(t *testing.T) (*app, *appTester, *atomic.Int32) {
	t.Helper()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`{"date":"2026-11-10","jpy":{"twd":0.22}}`))
	}))
	t.Cleanup(srv.Close)
	a, tt := startedApp(t, func(a *app) {
		a.rates = rates.New(rates.Config{Now: noon, URLs: []string{srv.URL + "/{tag}/{code}"}})
	})
	card := expense(func(e *rules.Expense) { e.PaymentMethod, e.Amount, e.Currency = rules.MethodCard, 10_000_000, "JPY" })
	market := rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {"2026-11-11": 0.21}}}
	if _, err := a.back.store.Commit(bg, []rules.Change{rules.NewTransaction{TxID: "tx", Entry: card, CreatedAt: noon()}}, noon(), market); err != nil {
		t.Fatal(err)
	}
	home := int64(2_150_000)
	card.SettledHomeAmount = &home
	if _, err := a.back.store.Commit(bg, []rules.Change{rules.EditTransaction{TxID: "tx", Entry: card}}, noon(), rules.Rates{}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	jobs(a).drain()
	tt.Frame()
	return a, tt, &asked
}

func TestEditingASettledForeignExpenseKeepsItsActualAmountUntilTheDateChanges(t *testing.T) {
	a, tt, asked := settledCardApp(t)
	want := storedAmounts{estimate: 0, subcat: 2_150_000, delta: -2_150_000, date: "2026-11-11"}
	if got := amountsInSQLite(t, a, "tx"); got != want {
		t.Fatalf("核銷後 SQLite 是 %+v，要 %+v", got, want)
	}

	askedBefore := asked.Load()
	tap(t, tt, "拉麵")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "刪除這筆交易", "¥10,000", "NT$2,150・已核銷")
	tap(t, tt, "備註")
	tt.Type("車站")
	click(t, tt, "完成")
	tt.Frame()
	wantTexts(t, tt, "車站", "NT$2,150・已核銷")
	tap(t, tt, "儲存")
	jobs(a).drain()
	tt.Frame()
	noButtons(t, tt, "儲存")
	want.note = "車站"
	if got := amountsInSQLite(t, a, "tx"); got != want {
		t.Fatalf("改備註後 SQLite 是 %+v，要 %+v", got, want)
	}
	if n := asked.Load() - askedBefore; n != 0 {
		t.Errorf("保留實際台幣時抓了 %d 次匯率", n)
	}

	tt.Advance(settleTime)
	tap(t, tt, "拉麵")
	jobs(a).drain()
	tt.Frame()
	wantTexts(t, tt, "NT$2,150・已核銷")
	tap(t, tt, "前一天")
	jobs(a).drain()
	tt.Frame()
	noTexts(t, tt, "NT$2,150・已核銷")
	wantTexts(t, tt, "≈ NT$2,200・估算")
	tap(t, tt, "儲存")
	jobs(a).drain()
	tt.Frame()
	noButtons(t, tt, "儲存")
	want = storedAmounts{estimate: 1, subcat: 2_200_000, delta: -2_200_000, note: "車站", date: "2026-11-10"}
	if got := amountsInSQLite(t, a, "tx"); got != want {
		t.Errorf("改交易日後 SQLite 是 %+v，要 %+v", got, want)
	}
}
