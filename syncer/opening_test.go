package syncer_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

var cashOpening = syncer.Opening{Date: "2026-11-01", Amount: 1_000_000, Version: 1}

func openingAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := newFakeAPI(t)
	f.serveByIDFrom("account-transactions-200.json")
	return f
}

func TestReadAccountsGivesTheOpeningBalanceOfEachAccount(t *testing.T) {
	acc := readAccounts(t, newSync(t, openingAPI(t), t.TempDir()))
	if got, ok := acc.Openings["cash"]; !ok || got != cashOpening {
		t.Errorf("現金的期初餘額 %+v（%v），要 %+v", got, ok, cashOpening)
	}
	if got, ok := acc.Openings["esun"]; ok {
		t.Errorf("玉山沒有期初餘額，讀到 %+v", got)
	}
}

func TestReadOpeningBalancesComeFromTheCacheOffline(t *testing.T) {
	f, dir := openingAPI(t), t.TempDir()
	readAccounts(t, newSync(t, f, dir))
	f.srv.Close()
	acc, ok := newSync(t, f, dir).CachedAccounts()
	if got := acc.Openings["cash"]; !ok || got != cashOpening || acc.Openings == nil {
		t.Errorf("快取的期初餘額 %+v（%v）", acc.Openings, ok)
	}
}

func TestOpeningBalancesAreNotReadAgainAtTheSameLedgerVersion(t *testing.T) {
	f := openingAPI(t)
	s := newSync(t, f, t.TempDir())
	readAccounts(t, s)
	f.takePaths()
	readAccounts(t, s)
	wantPaths(t, f, "/api/balances")
}

func TestAnAccountsCacheWithoutReadOpeningBalancesHasNoOpenings(t *testing.T) {
	f, dir := openingAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readAccounts(t, s)
	f.setVersion(9)
	f.breakEndpoint("/api/transactions-by-id")
	if _, err := s.ReadAccounts(t.Context()); err == nil {
		t.Fatal("期初餘額讀不到時沒有回錯誤")
	}
	if acc, ok := newSync(t, f, dir).CachedAccounts(); !ok || acc.LedgerVersion != 9 || acc.Openings != nil {
		t.Errorf("快取的餘額是版本 %d，期初餘額 %+v（%v）", acc.LedgerVersion, acc.Openings, ok)
	}
}

func TestASentOpeningBalanceMovesTheCachedOpenings(t *testing.T) {
	f, dir := openingAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readAccounts(t, s)
	sendChange(t, s, editOpening("cash", "2026-10-01", 2_000_000, 1))
	want := syncer.Opening{Date: "2026-10-01", Amount: 2_000_000, Version: 2}
	if acc, _ := newSync(t, f, dir).CachedAccounts(); acc.LedgerVersion != 9 || acc.Openings["cash"] != want {
		t.Errorf("版本 %d，期初餘額 %+v，要 %+v", acc.LedgerVersion, acc.Openings, want)
	}
}

func sendChange(t *testing.T, s *syncer.Sync, c rules.Change) {
	t.Helper()
	if _, err := s.Send(t.Context(), syncer.Submission{ID: syncer.NewID(), Changes: []rules.Change{c}}); err != nil {
		t.Fatal(err)
	}
}

func editOpening(accountID, date string, amount int64, seen int) rules.Change {
	return rules.EditTransaction{TxID: rules.OpeningTxID(accountID), SeenVersion: seen, Entry: rules.OpeningBalance{
		Date: date, PaymentAccountID: accountID, Amount: amount,
	}}
}

func TestALedgerWithoutPaymentAccountsReadsNoOpeningBalances(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/balances":
			_, _ = w.Write([]byte(`{"ledgerVersion":1,"balances":[]}`))
		case "/api/payment-accounts":
			_, _ = w.Write([]byte(`{"ledgerVersion":1,"payment_accounts":[]}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	s := syncer.New(syncer.Config{BaseURL: srv.URL, HTTP: http.DefaultClient, CacheDir: t.TempDir(), Now: time.Now})
	acc, err := s.ReadAccounts(t.Context())
	if err != nil || acc.Openings == nil {
		t.Errorf("沒有付款帳戶時讀到 %+v，錯誤 %v", acc.Openings, err)
	}
}

func TestANewAccountKeepsTheCachedOpeningBalancesOfTheOthers(t *testing.T) {
	f, dir := openingAPI(t), t.TempDir()
	s := newSync(t, f, dir)
	readAccounts(t, s)
	sendChange(t, s, rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "post", Name: "郵局", Currency: "TWD", Icon: "landmark", SortOrder: 4}})
	acc, _ := newSync(t, f, dir).CachedAccounts()
	if _, has := acc.Openings["post"]; acc.Openings["cash"] != cashOpening || has {
		t.Errorf("快取的期初餘額 %+v，要現金的期初餘額，郵局沒有", acc.Openings)
	}
}
