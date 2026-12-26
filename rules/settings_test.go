package rules_test

import (
	"strings"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func TestPaymentAccountCurrencyCannotChange(t *testing.T) {
	t.Parallel()
	changed := twdBank
	changed.Currency = "JPY"
	_, err := assembleRequest(t, settingsInput(rules.SavePaymentAccount{Account: changed}))
	assertInputError(t, err, rules.CodeCurrencyChanged, "付款帳戶的幣別建立後不能修改")
}

func TestLastUnarchivedPaymentAccountCannotBeArchived(t *testing.T) {
	t.Parallel()
	in := settingsInput()
	only := twdCash
	in.s.PaymentAccounts = []rules.PaymentAccount{only, {ID: "old", Name: "舊帳戶", Currency: "TWD", Archived: true}}
	only.Archived = true
	in.changes = []rules.Change{rules.SavePaymentAccount{Account: only}}
	_, err := assembleRequest(t, in)
	assertInputError(t, err, rules.CodeLastPaymentAccount, "至少要留一個沒有封存的付款帳戶")
}

func TestPaymentAccountNameMustBeUnique(t *testing.T) {
	t.Parallel()
	renamed := post
	renamed.Name = "玉山"
	_, err := assembleRequest(t, settingsInput(rules.SavePaymentAccount{Account: renamed}))
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「玉山」的付款帳戶")
}

func TestTagNameMustBeUnique(t *testing.T) {
	t.Parallel()
	in := settingsInput(rules.SaveTag{Tag: rules.Tag{ID: "t2", Name: "非必要"}})
	in.s.Tags = []rules.Tag{{ID: "t1", Name: "非必要"}}
	_, err := assembleRequest(t, in)
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「非必要」的標籤")
}

func TestNamesCannotBeEmpty(t *testing.T) {
	t.Parallel()
	cases := map[string]rules.Change{
		"付款帳戶": rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "new", Name: "  ", Currency: "TWD"}},
		"主類別":  rules.SaveCategory{Category: rules.Category{ID: "new", Kind: rules.KindExpense, Name: ""}},
		"子類別":  rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "new", CategoryID: "food", Name: " "}},
		"標籤":   rules.SaveTag{Tag: rules.Tag{ID: "new", Name: "\t"}},
		"店家":   rules.SaveMerchant{Merchant: rules.Merchant{ID: "new", Name: " "}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := assembleRequest(t, categoryInput(c))
			assertInputError(t, err, rules.CodeInvalidName, "")
		})
	}
}

func TestNamesAreTrimmed(t *testing.T) {
	t.Parallel()
	commit, err := assembleRequest(t, categoryInput(rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: " 旅行 "}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := commit.Rows.Tags[0].Name; got != "旅行" {
		t.Errorf("標籤名稱是 %q，要去掉前後空白的 \"旅行\"", got)
	}
}

func TestSameRowCannotBeSavedTwiceInOneCommit(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, settingsInput(
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "旅行"}},
		rules.SaveTag{Tag: rules.Tag{ID: "trip", Name: "出遊"}},
	))
	if err == nil {
		t.Fatal("同一個標籤送了 2 次，沒有回傳錯誤")
	}
}

func TestTransactionCanUseAccountAddedEarlierInTheSameCommit(t *testing.T) {
	t.Parallel()
	in := settingsInput(
		rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "taishin", Name: "台新", Kind: rules.AccountBank, Currency: "TWD"}},
		rules.NewTransaction{TxID: "6c3b9e2a-8f1d-4a7c-9e5b-2d4f6a8c0e13", Entry: rules.Expense{
			Date: "2026-11-12", Item: "午餐", SubcategoryID: "lunch", PaymentAccountID: "taishin", PaymentMethod: rules.MethodCard, Amount: 120, Currency: "TWD",
		}},
	)
	commit, err := assembleRequest(t, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := commit.Rows.InsertTransactions[0]; got.AccountID != "taishin" || got.AccountDelta != -120 || got.SubcatAmount != 120 {
		t.Errorf("交易是 %+v，要從台新扣 120", got)
	}
}

func TestNamesHaveALengthLimit(t *testing.T) {
	t.Parallel()
	long := func(n int) string { return strings.Repeat("字", n) }
	cases := []struct {
		name   string
		change rules.Change
		limit  int
	}{
		{"付款帳戶最多 30 個字", rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "new", Name: long(31), Kind: rules.AccountBank, Currency: "TWD"}}, 30},
		{"標籤最多 30 個字", rules.SaveTag{Tag: rules.Tag{ID: "new", Name: long(31)}}, 30},
		{"主類別最多 12 個字", rules.SaveCategory{Category: rules.Category{ID: "new", Kind: rules.KindExpense, Name: long(13)}}, 12},
		{"子類別最多 12 個字", rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "new", CategoryID: "food", Name: long(13)}}, 12},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := assembleRequest(t, categoryInput(c.change))
			assertInputError(t, err, rules.CodeInvalidName, "")
		})
	}
	if _, err := assembleRequest(t, categoryInput(rules.SaveTag{Tag: rules.Tag{ID: "new", Name: long(30)}})); err != nil {
		t.Errorf("30 個字的標籤被擋下：%v", err)
	}
}

func TestPaymentAccountCurrencyMustBeSupported(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, settingsInput(rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "new", Name: "比特幣", Kind: rules.AccountBank, Currency: "BTC"}}))
	assertInputError(t, err, rules.CodeUnsupportedCurrency, "不支援這個幣別")
}

func TestAccountKindCurrencyAndSettlementAreFixedAfterCreation(t *testing.T) {
	t.Parallel()
	kind, currency, settlement := twdCash, twdCash, broker
	kind.Kind = rules.AccountBank
	currency.Currency = "JPY"
	settlement.SettlementAccountID = "post"
	for name, c := range map[string]struct {
		account rules.PaymentAccount
		code    rules.ErrorCode
	}{
		"種類":   {kind, rules.CodeAccountKindChanged},
		"幣別":   {currency, rules.CodeCurrencyChanged},
		"交割帳戶": {settlement, rules.CodeSettlementChanged},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := assembleRequest(t, settingsInput(rules.SavePaymentAccount{Account: c.account}))
			assertInputError(t, err, c.code, "")
		})
	}
}

func TestEveryAccountKindCanBeCreated(t *testing.T) {
	t.Parallel()
	for _, a := range []rules.PaymentAccount{
		{ID: "wallet", Name: "零用金", Kind: rules.AccountCash, Currency: "TWD"},
		{ID: "taishin", Name: "台新", Kind: rules.AccountBank, Currency: "USD"},
		{ID: "icoca", Name: "ICOCA", Kind: rules.AccountICCard, Currency: "JPY"},
		{ID: "fubon", Name: "富邦證券", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "esun"},
	} {
		t.Run(string(a.Kind), func(t *testing.T) {
			if _, err := assembleRequest(t, settingsInput(rules.SavePaymentAccount{Account: a})); err != nil {
				t.Errorf("建立%s失敗：%v", a.Kind.Label(), err)
			}
		})
	}
}

func TestInvestmentAccountNeedsAnOpenTwdBankAsSettlement(t *testing.T) {
	t.Parallel()
	s := testSettings()
	s.PaymentAccounts = append(s.PaymentAccounts, rules.PaymentAccount{ID: "old-bank", Name: "舊銀行", Kind: rules.AccountBank, Currency: "TWD", Archived: true})
	for name, c := range map[string]rules.PaymentAccount{
		"沒有交割帳戶":     {ID: "fubon", Name: "富邦證券", Kind: rules.AccountInvestment, Currency: "TWD"},
		"交割帳戶是現金帳戶":  {ID: "fubon", Name: "富邦證券", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "cash"},
		"交割帳戶是外幣":    {ID: "fubon", Name: "富邦證券", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "esun-jpy"},
		"交割帳戶已封存":    {ID: "fubon", Name: "富邦證券", Kind: rules.AccountInvestment, Currency: "TWD", SettlementAccountID: "old-bank"},
		"非投資帳戶帶交割帳戶": {ID: "fubon", Name: "富邦證券", Kind: rules.AccountBank, Currency: "TWD", SettlementAccountID: "esun"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := assembleRequest(t, request{s: s, changes: []rules.Change{rules.SavePaymentAccount{Account: c}}})
			assertInputError(t, err, rules.CodeInvalidSettlementAccount, "")
		})
	}
	_, err := assembleRequest(t, settingsInput(rules.SavePaymentAccount{Account: rules.PaymentAccount{ID: "fubon", Name: "富邦證券", Kind: rules.AccountInvestment, Currency: "USD", SettlementAccountID: "esun"}}))
	assertInputError(t, err, rules.CodeUnsupportedCurrency, "投資帳戶只能是台幣")
}

func TestArchivingTheLastOpenAccountNeedsTheImportExemption(t *testing.T) {
	t.Parallel()
	s := testSettings()
	s.PaymentAccounts = []rules.PaymentAccount{twdCash}
	archived := twdCash
	archived.Archived = true
	_, err := assembleRequest(t, request{s: s, changes: []rules.Change{rules.SavePaymentAccount{Account: archived}}})
	assertInputError(t, err, rules.CodeLastPaymentAccount, "")
	if _, err := assembleRequest(t, request{s: s, changes: []rules.Change{rules.SavePaymentAccount{Account: archived, AllowArchiveLast: true}}}); err != nil {
		t.Errorf("匯入用的豁免仍被擋下：%v", err)
	}
}

func TestIconMustBeFromTheIconList(t *testing.T) {
	t.Parallel()
	_, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "snack", CategoryID: "food", Name: "點心", Icon: "rocket", Swatch: 1}}))
	assertInputError(t, err, rules.CodeInvalidIcon, "圖示必須是分類管理裡的其中一個")
}

func TestSubcategorySwatchIsANumberFromOneToTen(t *testing.T) {
	t.Parallel()
	for _, swatch := range []int{0, 11, -1} {
		_, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "snack", CategoryID: "food", Name: "點心", Swatch: swatch}}))
		assertInputError(t, err, rules.CodeInvalidSwatch, "色票號碼必須是 1 到 10")
	}
	commit, err := assembleRequest(t, categoryInput(rules.SaveSubcategory{Subcategory: rules.Subcategory{ID: "snack", CategoryID: "food", Name: "點心", Swatch: 10}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := commit.Rows.Subcategories[0].Swatch; got != 10 {
		t.Errorf("色票存成 %d，要 10", got)
	}
}
