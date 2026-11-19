package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// 交易的輸入存成交易列的 JSON（ADR-0013），rules.Decode 把讀到的交易解回 Entry。

// inputLedger 是 fxHistory 加上現金盤點用的系統子類別，現金帳戶還沒有交易。
func inputLedger() rules.CommitInput {
	in := fxInput(nil)
	in.History.Subcategories = append(in.History.Subcategories,
		rules.Subcategory{ID: rules.UnrecordedCashID, Kind: rules.KindExpense, Name: "未記錄的現金支出", IsSystem: true})
	in.History.AccountTransactions = map[string][]rules.StoredTransaction{twdCash.ID: {}}
	return in
}

// sentRow 送出一筆新交易，回傳它的交易列。
func sentRow(t *testing.T, in rules.CommitInput, txID string, e rules.Entry) rules.TransactionRow {
	t.Helper()
	in.Changes = []rules.Change{rules.NewTransaction{TxID: txID, Entry: e}}
	commit := assemble(t, in)
	for _, row := range commit.Rows.Transactions {
		if row.ID == txID {
			return row
		}
	}
	t.Fatalf("送出中沒有交易 %s", txID)
	return rules.TransactionRow{}
}

func decoded(t *testing.T, row rules.TransactionRow) rules.Entry {
	t.Helper()
	e, err := rules.Decode(rules.StoredTransaction{TransactionRow: row, Version: 1})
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
			if got := decoded(t, sentRow(t, inputLedger(), txID, e)); !reflect.DeepEqual(got, e) {
				t.Errorf("解碼得到 %#v，送出的是 %#v", got, e)
			}
		})
	}
}

// GLOSSARY「品項」：沒填品項時用子類別名。輸入存的是補過的品項，子類別改名後舊交易的品項不變。
func TestBlankItemIsStoredAsTheSubcategoryNameAndSurvivesARename(t *testing.T) {
	in := inputLedger()
	for i := range in.History.Subcategories {
		if in.History.Subcategories[i].ID == "lunch" {
			in.History.Subcategories[i].Name = "午餐"
		}
	}
	e := rules.Expense{Date: "2027-03-01", SubcategoryID: "lunch", PaymentAccountID: twdCash.ID, Amount: 120, Currency: rules.HomeCurrency}
	row := sentRow(t, in, "tx", e)
	for i := range in.History.Subcategories {
		if in.History.Subcategories[i].ID == "lunch" {
			in.History.Subcategories[i].Name = "中餐"
		}
	}
	got, ok := decoded(t, row).(rules.Expense)
	if !ok || got.Item != "午餐" {
		t.Errorf("子類別改名後解碼的品項是 %q，要 %q", got.Item, "午餐")
	}
	if got.PaymentMethod != rules.MethodCash {
		t.Errorf("沒填付款方式時輸入存現金帳戶的預設值 cash，收到 %q", got.PaymentMethod)
	}
}

func TestTransactionWithoutInputDoesNotDecode(t *testing.T) {
	stored := storedExpense("old", "2026-10-01", "lunch", twdCash.ID, 120)
	stored.Input = nil
	if e, err := rules.Decode(stored); err == nil {
		t.Errorf("沒有輸入的交易要回傳錯誤，收到 %#v", e)
	}
}

// storedOf 是送出的交易 txID 存進 D1 後讀回的樣子：交易列和它的分錄，版本 1。
func storedOf(t *testing.T, commit rules.Commit, txID string) rules.StoredTransaction {
	t.Helper()
	var stored rules.StoredTransaction
	for _, row := range commit.Rows.Transactions {
		if row.ID == txID {
			stored = rules.StoredTransaction{TransactionRow: row, Version: 1}
		}
	}
	if stored.ID == "" {
		t.Fatalf("送出中沒有交易 %s", txID)
	}
	for _, p := range commit.Rows.Postings {
		if p.TxID == txID {
			stored.Postings = append(stored.Postings, rules.StoredPosting{
				PaymentAccountID: p.PaymentAccountID, SubcategoryID: p.SubcategoryID, Amount: p.Amount,
				OrigCurrency: p.OrigCurrency, OrigAmount: p.OrigAmount, FxRate: p.FxRate, IsEstimate: p.IsEstimate,
			})
		}
	}
	return stored
}

func rowOf(t *testing.T, commit rules.Commit, txID string) rules.TransactionRow {
	t.Helper()
	return storedOf(t, commit, txID).TransactionRow
}

// 「待補算」只有 1 個意思：交易需要市場匯率，輸入裡沒有。
func TestTransactionNeedingAMissingMarketRateIsPendingFill(t *testing.T) {
	cases := map[string]rules.Expense{
		"台幣銀行帳戶刷外幣":  cardLunch("2027-06-01", "JPY", 180*yen),
		"外幣帳戶沒有換匯成本": fxLunch("2027-06-01", jpyCash.ID, 180*yen),
	}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			commit := assemble(t, fxInput(nil, rules.NewTransaction{TxID: "pay", Entry: e}))
			if !rowOf(t, commit, "pay").PendingFill {
				t.Error("沒有交易日的市場匯率時要是待補算")
			}
			withRateCommit := assemble(t, withRate(fxInput(nil, rules.NewTransaction{TxID: "pay", Entry: e}), "JPY", "2027-06-01", 0.21))
			if rowOf(t, withRateCommit, "pay").PendingFill {
				t.Error("有交易日的市場匯率時不是待補算")
			}
		})
	}
}

func TestTransactionNotNeedingAMarketRateIsNotPendingFill(t *testing.T) {
	commit := assemble(t, fxInput([]rules.StoredTransaction{storedExchangeIn("ex", "2027-04-01", 14500, 50000*yen)},
		rules.NewTransaction{TxID: "pay", Entry: fxLunch("2027-06-01", jpyCash.ID, 1000*yen)},
		rules.NewTransaction{TxID: "twd", Entry: expense("2027-06-01", "lunch", twdCash.ID, 120)}))
	for _, id := range []string{"pay", "twd"} {
		if rowOf(t, commit, id).PendingFill {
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
			pending := storedOf(t, assemble(t, fxInput(nil, rules.NewTransaction{TxID: "pay", Entry: e})), "pay")
			fill := withRate(fxInput([]rules.StoredTransaction{pending}, rules.FillEstimate{Before: pending}), "JPY", "2027-06-01", 0.21)
			if rowOf(t, assemble(t, fill), "pay").PendingFill {
				t.Error("補算後不是待補算")
			}
		})
	}
}
