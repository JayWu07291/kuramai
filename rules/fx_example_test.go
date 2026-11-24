package rules_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

const (
	fxRamenID    = "3c7e9a51-8d2f-4b6a-9e1c-5f0a2d4b8c63"
	fxExchangeID = "7f1b4d92-6a3e-4c8f-b5d0-2e9a8c1f6b47"
)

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
		Rates: rules.Rates{Market: map[string]map[string]rules.Rate{"JPY": {"2026-11-11": 0.2134}}},
		Actor: "iphone",
	}
}

func fxCascadeExample() rules.AssembleInput {
	return rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: fxExchangeID, Entry: rules.Transfer{
			Date: "2026-11-10", Item: "換日圓", FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 14500 * twd, ToAmount: 50000 * yen,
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

func TestAssembledCascadeMatchesFxCascadeRequestExample(t *testing.T) {
	_, l := sendInput(t, exampleLedger(t, exampleSettings()), fxExample())
	commit, _ := sendInput(t, l, fxCascadeExample())
	assertMatchesExample(t, commit, "commit-request-fx-cascade.json")
}
