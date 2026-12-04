package rules_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func sentTransaction(t *testing.T, l rules.Ledger, txID string, e rules.Entry) rules.StoredTransaction {
	t.Helper()
	_, l = fxSend(t, l, nil, rules.NewTransaction{TxID: txID, Entry: e})
	tx, ok := l.Transaction(txID)
	if !ok {
		t.Fatalf("記憶體帳本沒有交易 %s", txID)
	}
	return tx
}

func decoded(t *testing.T, tx rules.StoredTransaction) rules.Entry {
	t.Helper()
	e, err := rules.Decode(tx)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEveryKindOfTransactionDecodesToTheEntrySent(t *testing.T) {
	jpyLunch := fxLunch("2027-03-02", jpyCash.ID, 1000*yen)
	jpyLunch.PaymentMethod = rules.MethodCash
	entries := map[string]rules.Entry{
		"支出": rules.Expense{Date: "2027-03-01", Item: "午餐", Note: "同事請客", SubcategoryID: "lunch", PaymentAccountID: twdCash.ID,
			PaymentMethod: rules.MethodCash, Amount: 120, Currency: rules.HomeCurrency},
		"外幣支出": jpyLunch,
		"收入":   rules.Income{Date: "2027-03-05", Item: "薪資", SubcategoryID: "salary", PaymentAccountID: twdBank.ID, Amount: 30000, Currency: rules.HomeCurrency},
		"轉帳":   rules.Transfer{Date: "2027-03-08", Item: "ATM 提款", Note: "月初", FromAccountID: twdBank.ID, ToAccountID: twdCash.ID, Amount: 3000},
		"兌換":   exchangeIn("2027-03-09", 14500*twd, 50000*yen),
		"現金盤點": rules.CashCount{Date: "2027-03-10", PaymentAccountID: twdCash.ID, ActualAmount: 500},
		"期初餘額": rules.OpeningBalance{Date: "2027-01-01", PaymentAccountID: jpyBank.ID, Amount: 2900, OrigAmount: 10000 * yen},
	}
	for name, e := range entries {
		t.Run(name, func(t *testing.T) {
			txID := "tx"
			if o, ok := e.(rules.OpeningBalance); ok {
				txID = rules.OpeningTxID(o.PaymentAccountID)
			}
			if got := decoded(t, sentTransaction(t, fxCountLedger(t), txID, e)); !reflect.DeepEqual(got, e) {
				t.Errorf("解碼得到 %#v，送出的是 %#v", got, e)
			}
		})
	}
}

func jsonFieldName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	return name
}

func TestEveryEntryFieldRoundTripsAndIsAudited(t *testing.T) {
	s := testSettings()
	s.Subcategories = append(s.Subcategories,
		rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, IsSystem: true},
		rules.Subcategory{ID: rules.FxGainLossID, Kind: rules.KindExpense, IsSystem: true},
	)
	s.Tags = []rules.Tag{{ID: "trip", Name: "旅行"}}
	s.Merchants = []rules.Merchant{{ID: "shop", Name: "全聯"}}

	epayFx := rules.Expense{
		Date: "2027-03-01", Item: "拉麵", MerchantID: "shop", Note: "東京",
		SubcategoryID: "lunch", PaymentAccountID: twdBank.ID, PaymentMethod: rules.MethodEPay,
		Amount: 1000 * yen, Currency: "JPY", HomeAmount: 210 * twd, TagIDs: []string{"trip"},
	}
	income := rules.Income{
		Date: "2027-03-05", Item: "薪資", MerchantID: "shop", Note: "三月",
		SubcategoryID: "salary", PaymentAccountID: twdBank.ID,
		Amount: 30000 * twd, Currency: rules.HomeCurrency, TagIDs: []string{"trip"},
	}
	exchange := rules.Transfer{
		Date: "2027-03-09", Item: "換日圓", Note: "銀行",
		FromAccountID: twdBank.ID, ToAccountID: jpyCash.ID,
		Amount: 14500 * twd, ToAmount: 50000 * yen, TagIDs: []string{"trip"},
	}
	cashCount := rules.CashCount{Date: "2027-03-10", PaymentAccountID: twdCash.ID, ActualAmount: 500 * twd}
	opening := rules.OpeningBalance{Date: "2027-01-01", PaymentAccountID: jpyBank.ID, Amount: 2900 * twd, OrigAmount: 10000 * yen}

	cases := []struct {
		name      string
		entry     rules.Entry
		skipZero  map[string]bool
		skipAudit map[string]bool
	}{
		{name: "支出", entry: epayFx},
		{name: "收入", entry: income},
		{name: "轉帳", entry: exchange, skipZero: map[string]bool{"merchantId": true}, skipAudit: map[string]bool{"merchantId": true}},
		{name: "現金盤點", entry: cashCount},
		{name: "期初餘額", entry: opening},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rv := reflect.ValueOf(tc.entry)
			rt := rv.Type()
			var wantAudit []string
			for i := range rt.NumField() {
				f := rt.Field(i)
				name := jsonFieldName(f)
				if name == "" || name == "-" {
					continue
				}
				if !tc.skipZero[name] && rv.Field(i).IsZero() {
					t.Errorf("%s.%s 必須給非零值以驗證解碼與稽核", rt.Name(), f.Name)
				}
				if !tc.skipAudit[name] {
					wantAudit = append(wantAudit, name)
				}
			}

			txID := "tx"
			if o, ok := tc.entry.(rules.OpeningBalance); ok {
				txID = rules.OpeningTxID(o.PaymentAccountID)
			}
			commit, l := send(t, ledgerOf(t, s), rules.NewTransaction{TxID: txID, Entry: tc.entry})
			tx, _ := l.Transaction(txID)
			if got := decoded(t, tx); !reflect.DeepEqual(got, tc.entry) {
				t.Errorf("解碼得到 %#v，送出的是 %#v", got, tc.entry)
			}
			audit := auditOf(t, commit, txID)
			for _, field := range wantAudit {
				if _, ok := audit[field]; !ok {
					t.Errorf("%s 新增交易的稽核缺少欄位 %s", rt.Name(), field)
				}
			}
		})
	}
}

func TestBlankItemIsStoredAsTheSubcategoryNameAndSurvivesARename(t *testing.T) {
	s := testSettings()
	s.Categories = []rules.Category{catFood}
	for i := range s.Subcategories {
		if s.Subcategories[i].ID == "lunch" {
			s.Subcategories[i].Name, s.Subcategories[i].CategoryID = "午餐", "food"
		}
	}
	e := rules.Expense{Date: "2027-03-01", SubcategoryID: "lunch", PaymentAccountID: twdCash.ID, Amount: 120, Currency: rules.HomeCurrency}
	_, l := send(t, ledgerOf(t, s), rules.NewTransaction{TxID: "tx", Entry: e})
	_, l = send(t, l, rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "lunch", CategoryID: "food", Name: "中餐"}})
	tx, _ := l.Transaction("tx")
	got, ok := decoded(t, tx).(rules.Expense)
	if !ok || got.Item != "午餐" {
		t.Errorf("子類別改名後解碼的品項是 %q，要 %q", got.Item, "午餐")
	}
	if got.PaymentMethod != rules.MethodCash {
		t.Errorf("沒填付款方式時輸入存現金帳戶的預設值 cash，收到 %q", got.PaymentMethod)
	}
}

func TestTransactionWithoutInputDoesNotDecode(t *testing.T) {
	old := rules.StoredTransaction{TransactionRow: rules.TransactionRow{ID: "old", Kind: "expense", Date: "2026-10-01", Item: "支出"}, Version: 1}
	if e, err := rules.Decode(old); err == nil {
		t.Errorf("沒有輸入的交易要回傳錯誤，收到 %#v", e)
	}
}

func TestTransactionNeedingAMissingMarketRateIsPendingFill(t *testing.T) {
	cases := map[string]rules.Expense{
		"台幣銀行帳戶刷外幣":  cardLunch("2027-06-01", "JPY", 180*yen),
		"外幣帳戶沒有換匯成本": fxLunch("2027-06-01", jpyCash.ID, 180*yen),
	}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			_, l := fxSend(t, fxLedger(t), nil, rules.NewTransaction{TxID: "pay", Entry: e})
			if tx, _ := l.Transaction("pay"); !tx.PendingFill {
				t.Error("沒有交易日的市場匯率時要是待補算")
			}
			_, l = fxSend(t, fxLedger(t), jpyOn("2027-06-01", 0.21), rules.NewTransaction{TxID: "pay", Entry: e})
			if tx, _ := l.Transaction("pay"); tx.PendingFill {
				t.Error("有交易日的市場匯率時不是待補算")
			}
		})
	}
}

func TestTransactionNotNeedingAMarketRateIsNotPendingFill(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 14500*twd, 50000*yen))
	_, l = fxSend(t, l, nil,
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-06-01", jpyCash.ID, 1000*yen)},
		rules.NewTransaction{TxID: "twd", Entry: expense("2027-06-01", "lunch", twdCash.ID, 120)})
	for _, id := range []string{"pay", "twd"} {
		if tx, _ := l.Transaction(id); tx.PendingFill {
			t.Errorf("%s 用換匯成本或台幣，沒有市場匯率也不是待補算", id)
		}
	}
}

func TestFilledTransactionIsNoLongerPendingFill(t *testing.T) {
	for name, e := range map[string]rules.Expense{
		"台幣銀行帳戶刷外幣":  cardLunch("2027-06-01", "JPY", 180*yen),
		"外幣帳戶沒有換匯成本": fxLunch("2027-06-01", jpyCash.ID, 180*yen),
	} {
		t.Run(name, func(t *testing.T) {
			_, l := fxSend(t, fxLedger(t), nil, rules.NewTransaction{TxID: "pay", Entry: e})
			_, l = fxSend(t, l, jpyOn("2027-06-01", 0.21), rules.FillEstimate{TxID: "pay"})
			if tx, _ := l.Transaction("pay"); tx.PendingFill {
				t.Error("補算後不是待補算")
			}
		})
	}
}
