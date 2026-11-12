package rules_test

import (
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

// settingsExample 是送出範例 api-examples/commit-request-settings.json 的修改：
// 新增付款帳戶台新、主類別寵物和底下的子類別飼料、標籤旅行，並隱藏午餐的品項便當。
func settingsExample() rules.CommitInput {
	return categoryInput(
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "taishin", Name: "台新", Currency: "TWD", Icon: "landmark", SortOrder: 3}},
		rules.SaveCategory{Category: rules.Category{ID: "pet", Kind: rules.KindExpense, Name: "寵物", Icon: "heart", Color: "#c2703d", SortOrder: 10}},
		rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "pet-food", CategoryID: "pet", Name: "飼料", Icon: "cookie", Color: "#c2703d", SortOrder: 1}},
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行", SortOrder: 1}},
		rules.SaveItemPreference{SubcategoryID: "lunch", Item: "便當", Hidden: true},
	)
}

func TestAssembledSettingsMatchSettingsRequestExample(t *testing.T) {
	commit, err := rules.AssembleCommit(settingsExample())
	if err != nil {
		t.Fatal(err)
	}
	want := readExample(t, "commit-request-settings.json")
	delete(want, "commitId")
	delete(want, "ledgerVersion")
	if got := asJSON(t, commit); !reflect.DeepEqual(got, want) {
		t.Errorf("送出的內容和範例不同：\n收到 %v\n要 %v", got, want)
	}
}

func TestPaymentAccountCurrencyCannotChange(t *testing.T) {
	changed := twdBank
	changed.Currency = "JPY"
	_, err := rules.AssembleCommit(settingsInput(rules.SavePaymentAccount{Account: changed}))
	assertInputError(t, err, rules.CodeCurrencyChanged, "付款帳戶的幣別建立後不能修改")
}

func TestLastUnarchivedPaymentAccountCannotBeArchived(t *testing.T) {
	in := settingsInput()
	only := twdCash
	in.History.PaymentAccounts = []rules.PaymentAccount{only, {ID: "old", Name: "舊帳戶", Currency: "TWD", Archived: true}}
	only.Archived = true
	in.Changes = []rules.Change{rules.SavePaymentAccount{Account: only}}
	_, err := rules.AssembleCommit(in)
	assertInputError(t, err, rules.CodeLastPaymentAccount, "至少要留一個沒有封存的付款帳戶")
}

func TestPaymentAccountNameMustBeUnique(t *testing.T) {
	renamed := post
	renamed.Name = "玉山"
	_, err := rules.AssembleCommit(settingsInput(rules.SavePaymentAccount{Account: renamed}))
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「玉山」的付款帳戶")
}

func TestTagNameMustBeUnique(t *testing.T) {
	in := settingsInput(rules.SaveTag{Tag: rules.Tag{ID: "t2", Name: "非必要"}})
	in.History.Tags = []rules.Tag{{ID: "t1", Name: "非必要"}}
	_, err := rules.AssembleCommit(in)
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「非必要」的標籤")
}

func TestNamesAreTrimmedAndCannotBeEmpty(t *testing.T) {
	cases := map[string]rules.Change{
		"付款帳戶": rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "new", Name: "  ", Currency: "TWD"}},
		"主類別":  rules.SaveCategory{Category: rules.Category{ID: "new", Kind: rules.KindExpense, Name: ""}},
		"子類別":  rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "new", CategoryID: "food", Name: " "}},
		"標籤":   rules.SaveTag{Tag: rules.Tag{ID: "new", Name: "\t"}},
		"品項偏好": rules.SaveItemPreference{SubcategoryID: "lunch", Item: " "},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := rules.AssembleCommit(categoryInput(c))
			assertInputError(t, err, rules.CodeInvalidName, "")
		})
	}
	commit, err := rules.AssembleCommit(categoryInput(rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: " 旅行 "}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := commit.Rows.Tags[0].Name; got != "旅行" {
		t.Errorf("標籤名稱是 %q，要去掉前後空白的 \"旅行\"", got)
	}
}

func TestItemPreferenceNeedsAnUnarchivedSubcategory(t *testing.T) {
	in := categoryInput(rules.SaveItemPreference{SubcategoryID: "lunch", Item: "便當", Hidden: true})
	archived := subLunch
	archived.Archived = true
	in.History.Subcategories = []rules.Subcategory{archived}
	_, err := rules.AssembleCommit(in)
	assertInputError(t, err, rules.CodeInvalidSubcategory, "必須選擇一個子類別")
}

func TestSameRowCannotBeSavedTwiceInOneCommit(t *testing.T) {
	_, err := rules.AssembleCommit(settingsInput(
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}},
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "出遊"}},
	))
	if err == nil {
		t.Fatal("同一個標籤送了 2 次，沒有回傳錯誤")
	}
}

func TestTransactionCanUseAccountAddedEarlierInTheSameCommit(t *testing.T) {
	in := settingsInput(
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "taishin", Name: "台新", Currency: "TWD"}},
		rules.NewTransaction{TxID: "6c3b9e2a-8f1d-4a7c-9e5b-2d4f6a8c0e13", Entry: rules.Expense{
			Date: "2026-11-12", Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: "taishin", PaymentMethod: rules.MethodCard, Amount: 120, Currency: "TWD",
		}},
	)
	in.History.MonthTransactions["2026-11"] = []rules.StoredTransaction{}
	commit, err := rules.AssembleCommit(in)
	if err != nil {
		t.Fatal(err)
	}
	assertPostings(t, commit, "6c3b9e2a-8f1d-4a7c-9e5b-2d4f6a8c0e13", []posting{{subcategory: "lunch", amount: 120}, {account: "taishin", amount: -120}})
}
