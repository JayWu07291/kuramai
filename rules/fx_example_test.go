package rules_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 外幣的送出範例（api-examples/commit-request-fx*.json），接縫 2 依序送出：
//  1. commit-request-fx.json：新增付款帳戶現金（JPY），用它付 1,000 日圓的拉麵。池是空的，1,000 日圓全部是未補足，
//     依市場匯率 0.2134 估算成 213（ADR-0011）。
//  2. commit-request-fx-cascade.json：補記一筆更早的兌換，玉山 14,500 台幣換 50,000 日圓。兌換排在拉麵之前，拉麵不再是未補足，
//     成為連帶交易，改依換匯成本 0.29 算成 290。
const (
	fxRamenID    = "3c7e9a51-8d2f-4b6a-9e1c-5f0a2d4b8c63"
	fxExchangeID = "7f1b4d92-6a3e-4c8f-b5d0-2e9a8c1f6b47"
)

// exampleSettings 是接縫 2 的 resetLedger 之後的設定：付款帳戶現金、玉山，預設子類別中範例用到的午餐和匯兌損益。
func exampleSettings() rules.Settings {
	return rules.Settings{
		PaymentAccounts: []rules.PaymentAccount{
			{ID: "cash", Name: "現金", Currency: "TWD", IsCash: true, Icon: "wallet", SortOrder: 1},
			{ID: "esun", Name: "玉山", Currency: "TWD", Icon: "landmark", SortOrder: 2},
		},
		Categories: []rules.Category{
			{ID: "food", Kind: rules.KindExpense, Name: "飲食"},
			{ID: "other", Kind: rules.KindExpense, Name: "其他"},
		},
		Subcategories: []rules.Subcategory{
			{ID: "lunch", CategoryID: "food", Kind: rules.KindExpense, Name: "午餐"},
			{ID: rules.FxGainLossID, CategoryID: "other", Kind: rules.KindExpense, Name: "匯兌損益", IsSystem: true},
		},
	}
}

// exampleLedger 是設定 s、還沒有交易的記憶體帳本：每個幣別、每個付款帳戶，和範例新增的現金（JPY）都完整。
func exampleLedger(t *testing.T, s rules.Settings) rules.Ledger {
	t.Helper()
	l, err := ledgerOf(t, s).WithAccount(0, jpyCashExample.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

var jpyCashExample = rules.PaymentAccount{ID: "cash-jpy", Name: "現金（JPY）", Currency: "JPY", IsCash: true, Icon: "wallet", SortOrder: 3}

func fxExample() rules.AssembleInput {
	return rules.AssembleInput{
		Changes: []rules.Change{
			rules.SavePaymentAccount{Account: jpyCashExample},
			rules.NewTransaction{TxID: fxRamenID, Entry: rules.Expense{
				Date: "2026-11-11", Item: "拉麵", SubcategoryID: "lunch", PaymentAccountID: "cash-jpy",
				PaymentMethod: rules.MethodCash, Amount: 1000 * yen, Currency: "JPY",
			}},
		},
		Now:   time.Date(2026, 11, 11, 12, 30, 0, 0, time.UTC),
		Rates: rules.Rates{Market: map[string]map[string]int64{"JPY": {"2026-11-11": 21_340_000}}},
		Actor: "iphone",
	}
}

func fxCascadeExample() rules.AssembleInput {
	return rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: fxExchangeID, Entry: rules.Transfer{
			Date: "2026-11-10", Item: "換日圓", FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 14500, ToAmount: 50000 * yen,
		}}},
		Now:   time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC),
		Actor: "iphone",
	}
}

func assertMatchesExample(t *testing.T, commit rules.Commit, name string) {
	t.Helper()
	want := readExample(t, name)
	delete(want, "commitId")
	delete(want, "ledgerVersion")
	if got := asJSON(t, commit); !reflect.DeepEqual(got, want) {
		data, _ := json.MarshalIndent(commit, "", "  ")
		t.Errorf("送出的內容和 %s 不同，收到：\n%s", name, data)
	}
}

func TestAssembledForeignExpenseMatchesFxRequestExample(t *testing.T) {
	commit, _ := sendInput(t, exampleLedger(t, exampleSettings()), fxExample())
	assertMatchesExample(t, commit, "commit-request-fx.json")
}

// 第 2 個範例在套用第 1 個範例後的記憶體帳本上組裝，不用另外讀。
func TestAssembledCascadeMatchesFxCascadeRequestExample(t *testing.T) {
	_, l := sendInput(t, exampleLedger(t, exampleSettings()), fxExample())
	commit, _ := sendInput(t, l, fxCascadeExample())
	assertMatchesExample(t, commit, "commit-request-fx-cascade.json")
}
