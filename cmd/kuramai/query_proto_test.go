package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/cliproto"
	"github.com/JayWu07291/kuramai/rules"
	kuramaisync "github.com/JayWu07291/kuramai/sync"
	"github.com/JayWu07291/kuramai/sync/r2fake"
)

func (h *cliHarness) seedTransactions(t *testing.T) {
	t.Helper()
	var market rules.Rates
	market.SetMarket("JPY", "2026-11-05", 0.21)
	market.SetMarket("JPY", "2026-11-02", 0.21)
	market.Unavailable = []rules.RateDay{{Currency: "USD", Date: "2026-11-06"}}
	s := openTestStore(t, filepath.Join(h.dir, "test.db"))
	_, err := s.Commit(context.Background(), []rules.Change{
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "bank", Name: "銀行", Kind: rules.AccountBank, Currency: "TWD", Icon: "landmark"}},
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "yen", Name: "日圓", Kind: rules.AccountBank, Currency: "JPY", Icon: "landmark"}},
		saveCash(),
		rules.SaveMerchant{Merchant: rules.Merchant{ID: "bic", Name: "BicCamera"}},
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}},
		rules.SaveTag{Tag: rules.Tag{ID: "gift", Name: "禮物"}},
		rules.NewTransaction{TxID: "atm", CreatedAt: h.now, Entry: rules.Transfer{
			Date: "2026-11-04", Item: "提款", FromAccountID: "bank", ToAccountID: "cash", Amount: 3000 * rules.AmountScale,
		}},
		rules.NewTransaction{TxID: "camera", CreatedAt: h.now, Entry: rules.Expense{
			Date: "2026-11-05", Item: "相機", SubcategoryID: "electronics", PaymentAccountID: "bank", PaymentMethod: rules.MethodCard,
			Amount: 2000 * rules.AmountScale, Currency: "JPY", MerchantID: "bic", TagIDs: []string{"trip", "gift"}, Note: "第一行\n第二行",
		}},
		rules.SaveRecurringRule{Rule: rules.RecurringRule{
			ID: "rent", Kind: rules.KindExpense, SubcategoryID: "subscriptions", AccountID: "cash", PaymentMethod: rules.MethodCash,
			Item: "月費", Amount: 100500, Currency: "TWD", Freq: rules.FreqMonthly, Interval: 1, MonthDays: []int{3},
			StartDate: "2026-11-01", EndKind: rules.EndNever,
		}},
		rules.NewTransaction{TxID: "fee", CreatedAt: h.now, RecurringID: "rent", ScheduledDate: "2026-11-03", Entry: rules.Expense{
			Date: "2026-11-03", Item: "月費", SubcategoryID: "subscriptions", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash,
			Amount: 100500, Currency: "TWD",
		}},
		rules.NewTransaction{TxID: "book", CreatedAt: h.now, Entry: rules.Expense{
			Date: "2026-11-06", Item: "電子書", SubcategoryID: "electronics", PaymentAccountID: "bank", PaymentMethod: rules.MethodCard,
			Amount: 9990, Currency: "USD",
		}},
		rules.NewTransaction{TxID: "bag", CreatedAt: h.now, Entry: rules.Expense{
			Date: "2026-11-05", Item: "背包", SubcategoryID: "electronics", PaymentAccountID: "bank", PaymentMethod: rules.MethodEPay,
			Amount: 1000 * rules.AmountScale, Currency: "JPY", HomeAmount: 215 * rules.AmountScale,
		}},
		rules.NewTransaction{TxID: "exchange", CreatedAt: h.now, Entry: rules.Transfer{
			Date: "2026-11-02", Item: "換日圓", FromAccountID: "bank", ToAccountID: "yen", Amount: 2200 * rules.AmountScale, ToAmount: 10000 * rules.AmountScale,
		}},
		rules.NewTransaction{TxID: "count", CreatedAt: h.now, Entry: rules.CashCount{Date: "2026-11-07", PaymentAccountID: "cash", ActualAmount: 2800 * rules.AmountScale}},
		rules.SaveCategory{Category: rules.Category{ID: "learning", Kind: rules.KindExpense, Name: "學習", Icon: "book-open", SortOrder: 6, Archived: true}},
		rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "snacks", CategoryID: "food", Kind: rules.KindExpense, Name: "零食", Icon: "cookie", Swatch: 1, SortOrder: 6, Archived: true}},
	}, h.now, market)
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
}

const listText = `2026-11-07	盤點	未記錄的支出	盤點	99.5 TWD	現金
2026-11-06	支出	3C	電子書	9.99 USD	銀行
2026-11-05	支出	3C	相機	2000 JPY	銀行
2026-11-05	支出	3C	背包	1000 JPY	銀行
2026-11-04	轉帳	-	提款	3000 TWD	銀行 -> 現金
2026-11-03	支出	訂閱	月費	100.5 TWD	現金
2026-11-02	轉帳	匯兌損益	換日圓	2200 TWD	銀行 -> 日圓
`

const listEmptyText = `沒有符合條件的交易。
`

const statusText = `環境：test
配對狀態：未配對
synced_seq：0
ledger_version：1
待上傳變更：1
上次同步：-
狀態：none
`

const categoriesText = `[expense] 飲食 (food)
  - 早餐 (breakfast) icon=egg-fried swatch=1
  - 午餐 (lunch) icon=utensils swatch=1
  - 晚餐 (dinner) icon=soup swatch=1
  - 宵夜 (late-night) icon=moon swatch=1
  - 飲料 (drinks) icon=cup-soda swatch=1
  - 零食 (snacks) icon=cookie swatch=1 [封存]
[expense] 消費 (shopping)
  - 日用品 (daily-goods) icon=shopping-basket swatch=2
  - 衣物 (clothing) icon=shirt swatch=2
  - 3C (electronics) icon=laptop swatch=2
[expense] 娛樂 (entertainment)
  - 周邊 (merch) icon=sticker swatch=3
  - CD/碟片 (discs) icon=disc-3 swatch=3
  - 遊戲儲值 (game-top-up) icon=gamepad-2 swatch=3
  - 訂閱 (subscriptions) icon=repeat swatch=3
  - 門票 (tickets) icon=ticket swatch=3
[expense] 交通 (transport)
  - 大眾運輸 (public-transit) icon=bus swatch=4
  - 火車 (train) icon=train-front swatch=4
  - 計程車 (taxi) icon=car-taxi-front swatch=4
[expense] 生活 (living)
  - 房租 (rent) icon=house swatch=5
  - 水電瓦斯 (utilities) icon=zap swatch=5
  - 電話費 (phone-bill) icon=phone swatch=5
[expense] 學習 (learning) [封存]
  - 書籍 (books) icon=book-open swatch=6
  - 課程 (courses) icon=graduation-cap swatch=6
[expense] 健康 (health)
  - 醫療 (medical) icon=stethoscope swatch=7
  - 藥品 (medicine) icon=pill swatch=7
[expense] 數位 (digital)
  - 軟體 (software) icon=app-window swatch=8
  - 雲端服務 (cloud-services) icon=cloud swatch=8
[expense] 其他 (other)
  - 雜項 (misc) icon=ellipsis swatch=10
  - 匯兌損益 (fx-gain-loss) icon=repeat swatch=10 [系統]
  - 未記錄的支出 (unrecorded-expense) icon=wallet swatch=10 [系統]
[income] 薪水 (pay)
  - 薪資 (salary) icon=briefcase swatch=6
[income] 買賣 (trade)
[income] 投資 (investment)
  - 股利 (dividend) icon=trending-up swatch=8
  - 投資損益 (invest-gain-loss) icon=trending-up swatch=8 [系統]
[income] 其他 (other-income)
  - 獎學金 (scholarship) icon=award swatch=10
  - 家人給 (family) icon=users swatch=10
  - 其他 (other-income-misc) icon=ellipsis swatch=10
`

func TestQueryTextOutputIsUnchanged(t *testing.T) {
	h := newHarness(t)
	h.seedTransactions(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"list"}, listText},
		{[]string{"list", "--month", "2020-01"}, listEmptyText},
		{[]string{"status"}, statusText},
		{[]string{"categories", "list"}, categoriesText},
	} {
		if code, out, errOut := h.run(append(tc.args, "--env", "test")...); code != 0 || out != tc.want || errOut != "" {
			t.Errorf("%v = %d %q\n%s", tc.args, code, errOut, out)
		}
	}
}

func (h *cliHarness) data(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errOut := h.run(append(args, "--env", "test", "--json")...)
	env := mustEnvelope(t, code, out, errOut)
	if env.Outcome != cliproto.OutcomeOK {
		t.Fatalf("%v = %d %s", args, code, out)
	}
	return string(env.Data)
}

func wantJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := errors.Join(json.Unmarshal([]byte(got), &g), json.Unmarshal([]byte(want), &w)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("得到 %s\n要 %s", got, want)
	}
}

func TestListJSONCarriesEveryTransactionField(t *testing.T) {
	h := newHarness(t)
	wantJSON(t, h.data(t, "list"), `{"ledger_version":0,"transactions":[]}`)

	h.seedTransactions(t)
	const electronics = `"category":{"id":"shopping","name":"消費"},"subcategory":{"id":"electronics","name":"3C"},"account":{"id":"bank","name":"銀行"},"to_account":null,
"to_orig_currency":null,"to_orig_amount_milli":null,"to_account_delta_milli":null,"recurring_id":null,"scheduled_date":null,
"created_at":"2026-11-12T04:00:00Z","updated_at":"2026-11-12T04:00:00Z"`
	wantJSON(t, h.data(t, "list"), `{"ledger_version":1,"transactions":[
{"id":"count","date":"2026-11-07","kind":"cash_count","item":"盤點","orig_currency":"TWD","orig_amount_milli":99500,
"to_orig_currency":null,"to_orig_amount_milli":null,"account_delta_milli":-99500,"to_account_delta_milli":null,"subcat_amount_milli":99500,
"market_rate":null,"is_estimate":false,"pending_fill":false,"actual_amount_milli":2800000,"payment_method":null,
"category":{"id":"other","name":"其他"},"subcategory":{"id":"unrecorded-expense","name":"未記錄的支出"},"account":{"id":"cash","name":"現金"},"to_account":null,
"merchant":null,"tags":[],"note":null,"recurring_id":null,"scheduled_date":null,"created_at":"2026-11-12T04:00:00Z","updated_at":"2026-11-12T04:00:00Z"},
{"id":"book","date":"2026-11-06","kind":"expense","item":"電子書","orig_currency":"USD","orig_amount_milli":9990,
"account_delta_milli":0,"subcat_amount_milli":0,"market_rate":null,"is_estimate":true,"pending_fill":true,"actual_amount_milli":null,
"payment_method":"card","merchant":null,"tags":[],"note":null,`+electronics+`},
{"id":"camera","date":"2026-11-05","kind":"expense","item":"相機","orig_currency":"JPY","orig_amount_milli":2000000,
"account_delta_milli":-420000,"subcat_amount_milli":420000,"market_rate":0.21,"is_estimate":true,"pending_fill":false,"actual_amount_milli":null,
"payment_method":"card","merchant":{"id":"bic","name":"BicCamera"},"tags":[{"id":"trip","name":"旅行"},{"id":"gift","name":"禮物"}],"note":"第一行\n第二行",`+electronics+`},
{"id":"bag","date":"2026-11-05","kind":"expense","item":"背包","orig_currency":"JPY","orig_amount_milli":1000000,
"account_delta_milli":-215000,"subcat_amount_milli":215000,"market_rate":0.21,"is_estimate":false,"pending_fill":false,"actual_amount_milli":null,
"payment_method":"epay","merchant":null,"tags":[],"note":null,`+electronics+`},
{"id":"atm","date":"2026-11-04","kind":"transfer","item":"提款","orig_currency":"TWD","orig_amount_milli":3000000,
"to_orig_currency":null,"to_orig_amount_milli":null,"account_delta_milli":-3000000,"to_account_delta_milli":3000000,"subcat_amount_milli":0,
"market_rate":null,"is_estimate":false,"pending_fill":false,"actual_amount_milli":null,"payment_method":null,
"category":null,"subcategory":null,"account":{"id":"bank","name":"銀行"},"to_account":{"id":"cash","name":"現金"},"merchant":null,"tags":[],"note":null,
"recurring_id":null,"scheduled_date":null,"created_at":"2026-11-12T04:00:00Z","updated_at":"2026-11-12T04:00:00Z"},
{"id":"fee","date":"2026-11-03","kind":"expense","item":"月費","orig_currency":"TWD","orig_amount_milli":100500,
"to_orig_currency":null,"to_orig_amount_milli":null,"account_delta_milli":-100500,"to_account_delta_milli":null,"subcat_amount_milli":100500,
"market_rate":null,"is_estimate":false,"pending_fill":false,"actual_amount_milli":null,"payment_method":"cash",
"category":{"id":"entertainment","name":"娛樂"},"subcategory":{"id":"subscriptions","name":"訂閱"},"account":{"id":"cash","name":"現金"},"to_account":null,
"merchant":null,"tags":[],"note":null,"recurring_id":"rent","scheduled_date":"2026-11-03","created_at":"2026-11-12T04:00:00Z","updated_at":"2026-11-12T04:00:00Z"},
{"id":"exchange","date":"2026-11-02","kind":"transfer","item":"換日圓","orig_currency":"TWD","orig_amount_milli":2200000,
"to_orig_currency":"JPY","to_orig_amount_milli":10000000,"account_delta_milli":-2200000,"to_account_delta_milli":10000000,"subcat_amount_milli":100000,
"market_rate":0.21,"is_estimate":false,"pending_fill":false,"actual_amount_milli":null,"payment_method":null,
"category":{"id":"other","name":"其他"},"subcategory":{"id":"fx-gain-loss","name":"匯兌損益"},"account":{"id":"bank","name":"銀行"},"to_account":{"id":"yen","name":"日圓"},
"merchant":null,"tags":[],"note":null,"recurring_id":null,"scheduled_date":null,"created_at":"2026-11-12T04:00:00Z","updated_at":"2026-11-12T04:00:00Z"}]}`)
}

func TestClientListPassesFilters(t *testing.T) {
	h := newHarness(t)
	h.seedTransactions(t)
	client := h.client(t)
	ctx := context.Background()

	all, err := client.List(ctx, cliproto.ListRequest{})
	if err != nil || len(all.Data.Transactions) != 7 || all.Data.LedgerVersion != 1 {
		t.Fatalf("List() = %+v（%v）", all, err)
	}
	one, err := client.List(ctx, cliproto.ListRequest{Month: "2026-11", Limit: 1})
	if err != nil || len(one.Data.Transactions) != 1 || one.Data.Transactions[0].ID != "count" {
		t.Errorf("Limit 1 = %+v（%v）", one, err)
	}
	none, err := client.List(ctx, cliproto.ListRequest{Month: "2020-01"})
	if err != nil || len(none.Data.Transactions) != 0 {
		t.Errorf("2020-01 = %+v（%v）", none, err)
	}
	wantCode(t, second(client.List(ctx, cliproto.ListRequest{Month: "bad"})), cliproto.CodeUsage)
	wantCode(t, second(client.List(ctx, cliproto.ListRequest{Limit: -1})), cliproto.CodeUsage)
	wantCode(t, second(client.List(ctx, cliproto.ListRequest{Sync: true})), cliproto.CodeSyncNotPaired)
}

func second[T any](_ T, err error) error { return err }

func wantCode(t *testing.T, err error, code cliproto.Code) {
	t.Helper()
	var cmdErr *cliproto.Error
	if !errors.As(err, &cmdErr) || cmdErr.Code != code {
		t.Errorf("得到 %v，要 %s", err, code)
	}
}

func TestCategoriesListJSONCarriesArchivedAndSystemFlags(t *testing.T) {
	h := newHarness(t)
	h.seedTransactions(t)
	res, err := h.client(t).CategoriesList(context.Background(), cliproto.CategoriesListRequest{})
	if err != nil || res.Data.LedgerVersion != 1 || len(res.Data.Categories) != 13 {
		t.Fatalf("CategoriesList() = %+v（%v）", res, err)
	}
	var data struct {
		Categories []json.RawMessage `json:"categories"`
	}
	if err := json.Unmarshal([]byte(h.data(t, "categories", "list")), &data); err != nil {
		t.Fatal(err)
	}
	wantJSON(t, string(data.Categories[5]), `{"id":"learning","kind":"expense","name":"學習","icon":"book-open","sort_order":6,"archived":true,"subcategories":[
{"id":"books","category_id":"learning","kind":"expense","name":"書籍","icon":"book-open","swatch":6,"sort_order":1,"is_system":false,"archived":false},
{"id":"courses","category_id":"learning","kind":"expense","name":"課程","icon":"graduation-cap","swatch":6,"sort_order":2,"is_system":false,"archived":false}]}`)
	wantJSON(t, string(data.Categories[10]), `{"id":"trade","kind":"income","name":"買賣","icon":"hand-coins","sort_order":2,"archived":false,"subcategories":[]}`)
	snacks := res.Data.Categories[0].Subcategories[5]
	fx := res.Data.Categories[8].Subcategories[1]
	if snacks.ID != "snacks" || !snacks.Archived || snacks.IsSystem || fx.ID != "fx-gain-loss" || !fx.IsSystem || fx.Archived {
		t.Errorf("snacks = %+v，fx = %+v", snacks, fx)
	}
	wantCode(t, second(h.client(t).CategoriesList(context.Background(), cliproto.CategoriesListRequest{Sync: true})), cliproto.CodeSyncNotPaired)
}

func TestStatusJSONReportsTheSyncState(t *testing.T) {
	h := newHarness(t)
	wantJSON(t, h.data(t, "status"), `{"env":"test","paired":false,"synced_seq":0,"ledger_version":0,"pending_changes":0,"last_sync_at":null,"sync_status":"none"}`)

	srv := r2fake.New("kuramai-test", "test-access", func() time.Time { return h.now })
	t.Cleanup(srv.Close)
	initPairedTestEnv(t, h, srv)
	h.commit(t, "test", saveCash())
	if code, _, errOut := h.run("sync", "--env", "test"); code != 0 {
		t.Fatalf("sync = %d %s", code, errOut)
	}
	h.seedTransactions(t)
	wantJSON(t, h.data(t, "status"), `{"env":"test","paired":true,"synced_seq":1,"ledger_version":2,"pending_changes":1,"last_sync_at":"2026-11-12T04:00:00Z","sync_status":"none"}`)

	res, err := h.client(t).Status(context.Background(), cliproto.StatusRequest{Sync: true})
	if err != nil || res.Data.Env != cliproto.EnvTest || res.Data.SyncStatus != cliproto.SyncStatusNone || *res.Data.PendingChanges != 1 {
		t.Errorf("Status(Sync) = %+v（%v）", res, err)
	}
	srv.SetAccessKeyID("rotated")
	wantCode(t, second(h.client(t).Status(context.Background(), cliproto.StatusRequest{Sync: true})), cliproto.CodeSyncAuthFailed)
	res, err = h.client(t).Status(context.Background(), cliproto.StatusRequest{})
	if err != nil || res.Data.SyncStatus != cliproto.SyncStatusAuthFailed || res.Data.SyncError != nil {
		t.Errorf("Status() = %+v（%v）", res, err)
	}
}

type lockedCredStore struct{ kuramaisync.CredStore }

func (lockedCredStore) Load(string) (kuramaisync.Credentials, error) {
	return kuramaisync.Credentials{}, errors.New("憑證檔正由其他程序使用")
}

func TestLocalStatusSurvivesUnknownSyncState(t *testing.T) {
	corruptState := func(t *testing.T, h *cliHarness) {
		if err := os.WriteFile(filepath.Join(h.dir, "test.sync_state.json"), []byte("{壞"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lockCreds := func(_ *testing.T, h *cliHarness) { h.credStore = lockedCredStore{h.creds} }
	cases := []struct {
		name  string
		setup func(*testing.T, *cliHarness)
		want  string
		cause string
		text  []string
	}{
		{"狀態檔損毀", corruptState,
			`{"env":"test","paired":true,"synced_seq":null,"ledger_version":2,"pending_changes":null,"last_sync_at":null,"sync_status":"unknown"}`,
			"test.sync_state.json",
			[]string{"配對狀態：已配對", "synced_seq：未知", "ledger_version：2", "待上傳變更：未知", "上次同步：未知", "狀態：未知"}},
		{"憑證讀不到", lockCreds,
			`{"env":"test","paired":null,"synced_seq":1,"ledger_version":2,"pending_changes":null,"last_sync_at":"2026-11-12T04:00:00Z","sync_status":"unknown"}`,
			"憑證檔正由其他程序使用",
			[]string{"配對狀態：未知", "synced_seq：1", "ledger_version：2", "待上傳變更：未知", "上次同步：2026-11-12T04:00:00Z", "狀態：未知"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			srv := r2fake.New("kuramai-test", "test-access", func() time.Time { return h.now })
			t.Cleanup(srv.Close)
			initPairedTestEnv(t, h, srv)
			h.commit(t, "test", saveCash())
			if code, _, errOut := h.run("sync", "--env", "test"); code != 0 {
				t.Fatalf("sync = %d %s", code, errOut)
			}
			h.seedTransactions(t)
			tc.setup(t, h)

			var data map[string]json.RawMessage
			if err := json.Unmarshal([]byte(h.data(t, "status")), &data); err != nil {
				t.Fatal(err)
			}
			var syncErr cliproto.Error
			if err := json.Unmarshal(data["sync_error"], &syncErr); err != nil {
				t.Fatal(err)
			}
			if syncErr.Code != "SYNC_STATE_UNKNOWN" || syncErr.Category != "sync" || !strings.Contains(syncErr.Message, tc.cause) {
				t.Errorf("sync_error = %+v", syncErr)
			}
			delete(data, "sync_error")
			rest, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			wantJSON(t, string(rest), tc.want)

			code, out, errOut := h.run("status", "--env", "test")
			lines := strings.Split(out, "\n")
			for _, want := range tc.text {
				if !slices.Contains(lines, want) {
					t.Errorf("文字輸出缺少 %q：%s", want, out)
				}
			}
			if code != 0 || errOut != "" || !strings.Contains(out, tc.cause) {
				t.Errorf("文字模式 = %d %q %q", code, out, errOut)
			}

			wantCode(t, second(h.client(t).Status(context.Background(), cliproto.StatusRequest{Sync: true})), cliproto.CodeSyncStateUnknown)
			if code, _, _ := h.run("status", "--sync", "--env", "test"); code != 1 {
				t.Errorf("status --sync = %d，要 1", code)
			}
		})
	}
}

var bento = cliproto.AddSubcategoryRequest{Category: "飲食", Kind: "expense", Name: "便當", Icon: "utensils", Swatch: 1}

func bentoFlags(extra ...string) []string {
	return append([]string{"categories", "add", "--env", "test", "--category", "飲食", "--name", "便當", "--icon", "utensils", "--swatch", "1"}, extra...)
}

func (h *cliHarness) subcategoriesNamed(t *testing.T, name string) []cliproto.SubcategoryItem {
	t.Helper()
	res, err := h.client(t).CategoriesList(context.Background(), cliproto.CategoriesListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var out []cliproto.SubcategoryItem
	for _, cat := range res.Data.Categories {
		for _, s := range cat.Subcategories {
			if s.Name == name {
				out = append(out, s)
			}
		}
	}
	return out
}

func wantAdded(t *testing.T, h *cliHarness, got cliproto.AddSubcategoryResult, version int64) {
	t.Helper()
	want := cliproto.SubcategoryItem{ID: got.Subcategory.ID, CategoryID: "food", Kind: "expense", Name: "便當", Icon: "utensils", Swatch: 1, SortOrder: 7}
	if got.LedgerVersion != version || got.Subcategory.ID == "" || got.Subcategory != want {
		t.Errorf("得到 %+v，要 v%d %+v", got, version, want)
	}
	if stored := h.subcategoriesNamed(t, "便當"); !slices.Equal(stored, []cliproto.SubcategoryItem{want}) {
		t.Errorf("帳本裡是 %+v，要 %+v", stored, want)
	}
}

func TestCategoriesAddWritesOnlyTheLocalLedgerByDefault(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
	}{
		{"未配對", func(*testing.T, *writeHarness) {}},
		{"離線", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.srv.Close()
		}},
		{"狀態不明", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			if err := os.WriteFile(filepath.Join(h.dir, "test.sync_state.json"), []byte("{壞"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"憑證讀不到", func(_ *testing.T, h *writeHarness) { h.credStore = lockedCredStore{h.creds} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			res, err := h.client(t).AddSubcategory(context.Background(), bento, cliproto.WriteOptions{})
			if err != nil || res.Outcome != cliproto.OutcomeOK || res.Sync != nil {
				t.Fatalf("AddSubcategory() = %+v（%v）", res, err)
			}
			wantAdded(t, h.cliHarness, res.Data, 1)
			if len(h.calls) != 0 {
				t.Errorf("預設不得碰雲端：%v", h.calls)
			}
		})
	}

	h := newHarness(t)
	code, out, errOut := h.run(bentoFlags()...)
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "已新增子類別 便當（") || !strings.Contains(out, "已寫入本機，尚未上傳") {
		t.Errorf("文字模式 = %d %q %q", code, out, errOut)
	}
}

func TestCategoriesAddWithSyncPullsBeforeWritingThenPushes(t *testing.T) {
	h := newWriteHarness(t)
	h.rates = failIfCalledRates{t: t}
	h.pair(t)
	h.seedTransactions(t)
	res, err := h.client(t).AddSubcategory(context.Background(), bento, cliproto.WriteOptions{Sync: true})
	if err != nil || res.Outcome != cliproto.OutcomeOK || res.Sync == nil || !res.Sync.Uploaded || res.Sync.Seq != 1 {
		t.Fatalf("AddSubcategory(Sync) = %+v（%v）", res, err)
	}
	wantAdded(t, h.cliHarness, res.Data, 2)
	if len(h.calls) < 2 || h.calls[0] != "list" || !slices.Contains(h.calls, "put") {
		t.Errorf("雲端呼叫 = %v，要先拉取再上傳", h.calls)
	}

	other := newWriteHarness(t)
	other.creds = h.creds
	_, err = other.client(t).AddSubcategory(context.Background(), bento, cliproto.WriteOptions{Sync: true})
	wantCode(t, err, cliproto.CodeDuplicateName)
	if n := len(other.subcategoriesNamed(t, "便當")); n != 1 {
		t.Errorf("拉取後的帳本有 %d 個便當，要 1", n)
	}
}

func TestCategoriesAddStopsWhenPullFails(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testing.T, *writeHarness)
		code  cliproto.Code
	}{
		{"未配對", func(*testing.T, *writeHarness) {}, cliproto.CodeSyncNotPaired},
		{"網路錯誤", func(t *testing.T, h *writeHarness) {
			h.pair(t)
			h.hook.listErr = errors.New("no route")
		}, cliproto.CodeSyncFailed},
		{"憑證讀不到", func(_ *testing.T, h *writeHarness) { h.credStore = lockedCredStore{h.creds} }, cliproto.CodeSyncStateUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			tc.setup(t, h)
			_, err := h.client(t).AddSubcategory(context.Background(), bento, cliproto.WriteOptions{Sync: true})
			wantCode(t, err, tc.code)
			if got := h.subcategoriesNamed(t, "便當"); len(got) != 0 {
				t.Errorf("拉取失敗仍寫入本機：%+v", got)
			}
		})
	}
}

func TestCategoriesAddKeepsTheLocalResultWhenPushFails(t *testing.T) {
	cases := []struct {
		name string
		hook func(*writeHarness)
		code cliproto.Code
	}{
		{"網路錯誤", func(h *writeHarness) { h.hook.putErr = errors.New("connection reset") }, cliproto.CodeSyncFailed},
		{"憑證失效", func(h *writeHarness) { h.hook.putErr = kuramaisync.ErrAuthFailed }, cliproto.CodeSyncAuthFailed},
		{"分歧", func(h *writeHarness) { h.hook.putErr = kuramaisync.ErrPreconditionFailed }, cliproto.CodeSyncDiverged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newWriteHarness(t)
			h.pair(t)
			tc.hook(h)
			res, err := h.client(t).AddSubcategory(context.Background(), bento, cliproto.WriteOptions{Sync: true})
			if err != nil || res.Outcome != cliproto.OutcomePartial || res.Error.Code != cliproto.CodeSyncIncomplete {
				t.Fatalf("AddSubcategory() = %+v（%v）", res, err)
			}
			if res.Sync == nil || res.Sync.Uploaded || res.Sync.Error == nil || res.Sync.Error.Code != tc.code {
				t.Errorf("sync = %+v，要 %s", res.Sync, tc.code)
			}
			wantAdded(t, h.cliHarness, res.Data, 1)

			text := newWriteHarness(t)
			text.pair(t)
			tc.hook(text)
			code, out, errOut := text.run(bentoFlags("--sync")...)
			if code != 5 || !strings.Contains(out, "已新增子類別 便當") || strings.Contains(out, "已上傳") {
				t.Errorf("文字模式 = %d %q", code, out)
			}
			for _, want := range []string{"本機已經寫入", "不得重複送出", "kuramai sync --env test"} {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr 缺少 %q：%q", want, errOut)
				}
			}
		})
	}
}

func TestCategoriesAddChecksTheExpectedVersion(t *testing.T) {
	h := newHarness(t)
	client := h.client(t)
	at := func(v int64) cliproto.WriteOptions { return cliproto.WriteOptions{ExpectedVersion: &v} }

	_, err := client.AddSubcategory(context.Background(), bento, at(3))
	wantCode(t, err, cliproto.CodeVersionConflict)
	if got := h.subcategoriesNamed(t, "便當"); len(got) != 0 {
		t.Errorf("版本不符仍寫入：%+v", got)
	}
	res, err := client.AddSubcategory(context.Background(), bento, at(0))
	if err != nil {
		t.Fatal(err)
	}
	wantAdded(t, h, res.Data, 1)

	code, out, errOut := h.run(bentoFlags("--expected-version", "0", "--json")...)
	env := mustEnvelope(t, code, out, errOut)
	if code != 1 || env.Error == nil || env.Error.Category != "conflict" || env.Error.Code != "VERSION_CONFLICT" {
		t.Errorf("用舊版本重送 = %d %s", code, out)
	}
	for _, bad := range []string{"x", "-1", ""} {
		if code, _, _ := h.run(bentoFlags("--expected-version=" + bad)...); code != 2 {
			t.Errorf("--expected-version=%s = %d，要 2", bad, code)
		}
	}
}

func TestCategoriesAddReadsTheRequestFromInput(t *testing.T) {
	const body = `{"category":"food","name":"便當","icon":"utensils","swatch":1}`
	path := writeTempFile(t, "add.json", []byte(body))
	for _, input := range []string{path, "-"} {
		h := newHarness(t)
		h.stdin = strings.NewReader(body)
		code, out, errOut := h.run("categories", "add", "--env", "test", "--json", "--input", input)
		env := mustEnvelope(t, code, out, errOut)
		var data cliproto.AddSubcategoryResult
		if err := json.Unmarshal(env.Data, &data); err != nil || code != 0 {
			t.Fatalf("--input %s = %d %s（%v）", input, code, out, err)
		}
		wantAdded(t, h, data, 1)
	}

	h := newHarness(t)
	for _, field := range []string{"--category=food", "--kind=expense", "--name=便當", "--icon=utensils", "--swatch=1"} {
		code, out, errOut := h.run("categories", "add", "--env", "test", "--json", "--input", path, field)
		if env := mustEnvelope(t, code, out, errOut); code != 2 || env.Error.Code != cliproto.CodeUsage {
			t.Errorf("--input 併用 %s = %d %s", field, code, out)
		}
	}
	for _, req := range []cliproto.AddSubcategoryRequest{
		{Category: "food", Icon: "utensils", Swatch: 1},
		{Category: "food", Name: "便當", Icon: "utensils", Swatch: 11},
		{Category: "food", Kind: "transfer", Name: "便當", Icon: "utensils", Swatch: 1},
		{Category: "沒有這類", Name: "便當", Icon: "utensils", Swatch: 1},
	} {
		_, err := h.client(t).AddSubcategory(context.Background(), req, cliproto.WriteOptions{})
		wantCode(t, err, cliproto.CodeUsage)
	}
	_, err := h.client(t).AddSubcategory(context.Background(), cliproto.AddSubcategoryRequest{Category: "food", Name: "便當", Icon: "bogus", Swatch: 1}, cliproto.WriteOptions{})
	wantCode(t, err, cliproto.CodeInvalidIcon)
	if got := h.subcategoriesNamed(t, "便當"); len(got) != 0 {
		t.Errorf("請求無效仍寫入：%+v", got)
	}
}
