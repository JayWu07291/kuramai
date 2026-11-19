package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 交易的輸入存成交易列的 JSON（ADR-0013），rules.Decode 把記憶體帳本中的交易解回 Entry。

// sentTransaction 在 l 上送出一筆新交易，回傳套用後記憶體帳本中的它。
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
		"兌換":   exchangeIn("2027-03-09", 14500, 50000*yen),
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

// GLOSSARY「品項」：沒填品項時用子類別名。輸入存的是補過的品項，子類別改名後舊交易的品項不變。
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

// 「待補算」只有 1 個意思：交易需要市場匯率，輸入裡沒有。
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
			_, l = fxSend(t, fxLedger(t), jpyOn("2027-06-01", 21_000_000), rules.NewTransaction{TxID: "pay", Entry: e})
			if tx, _ := l.Transaction("pay"); tx.PendingFill {
				t.Error("有交易日的市場匯率時不是待補算")
			}
		})
	}
}

func TestTransactionNotNeedingAMarketRateIsNotPendingFill(t *testing.T) {
	_, l := fxSend(t, fxLedger(t), nil, exchangeInto("ex", "2027-04-01", 14500, 50000*yen))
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
			_, l = fxSend(t, l, jpyOn("2027-06-01", 21_000_000), rules.FillEstimate{TxID: "pay"})
			if tx, _ := l.Transaction("pay"); tx.PendingFill {
				t.Error("補算後不是待補算")
			}
		})
	}
}
