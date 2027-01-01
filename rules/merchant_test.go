package rules_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

var dintaifung = rules.Merchant{ID: "dintaifung", Name: "鼎泰豐"}

func merchantSettings(merchants ...rules.Merchant) rules.Settings {
	s := testSettings()
	s.Categories, s.Subcategories, s.Merchants = allCategories, allSubs, merchants
	return s
}

func merchantLedger(t *testing.T) rules.Ledger {
	t.Helper()
	return ledgerOf(t, merchantSettings(dintaifung))
}

func dinnerAt(merchantID string) rules.Expense {
	return rules.Expense{
		Date: "2026-11-12", Item: "小籠包", MerchantID: merchantID, SubcategoryID: "dinner",
		PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 800, Currency: "TWD",
	}
}

func salaryFrom(merchantID string) rules.Income {
	return rules.Income{
		Date: "2026-11-05", Item: "十一月薪資", MerchantID: merchantID, SubcategoryID: "salary",
		PaymentAccountID: "esun", Amount: 31000, Currency: "TWD",
	}
}

func recorded(t *testing.T, entry rules.Entry) rules.TransactionRow {
	t.Helper()
	_, l := send(t, merchantLedger(t), rules.NewTransaction{TxID: "tx-1", Entry: entry})
	tx, _ := l.Transaction("tx-1")
	return tx
}

func TestExpenseAndIncomeCanHaveAMerchant(t *testing.T) {
	t.Parallel()
	cases := map[string]rules.Entry{"支出": dinnerAt("dintaifung"), "收入": salaryFrom("dintaifung")}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			if got := recorded(t, e).MerchantID; got == nil || *got != "dintaifung" {
				t.Errorf("merchant_id 是 %v，要 dintaifung", got)
			}
		})
	}
}

func TestExpenseAndIncomeCanHaveNoMerchant(t *testing.T) {
	t.Parallel()
	cases := map[string]rules.Entry{"支出": dinnerAt(""), "收入": salaryFrom("")}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			if got := recorded(t, e).MerchantID; got != nil {
				t.Errorf("merchant_id 是 %q，要 null", *got)
			}
		})
	}
}

func TestMerchantMustExist(t *testing.T) {
	t.Parallel()
	err := assemble(merchantLedger(t), rules.NewTransaction{TxID: "tx-1", Entry: dinnerAt("no-such-merchant")})
	assertInputError(t, err, rules.CodeInvalidMerchant, "找不到這個店家")
}

func TestEmptyItemIsSavedAsSubcategoryName(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		entry rules.Entry
		want  string
	}{
		"支出，有店家":  {func() rules.Expense { e := dinnerAt("dintaifung"); e.Item = ""; return e }(), "晚餐"},
		"支出，只有空白": {func() rules.Expense { e := dinnerAt(""); e.Item = "  "; return e }(), "晚餐"},
		"收入":      {func() rules.Income { e := salaryFrom(""); e.Item = ""; return e }(), "薪資"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := recorded(t, c.entry).Item; got != c.want {
				t.Errorf("品項是 %q，要 %q", got, c.want)
			}
		})
	}
}

func TestChoosingAMerchantPrefillsLastSubcategoryAccountAndItem(t *testing.T) {
	t.Parallel()
	_, l := send(t, merchantLedger(t), rules.NewTransaction{TxID: "tx-1", Entry: dinnerAt("dintaifung")})
	got := rules.MerchantPrefill("dintaifung", l.Settings())
	want := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}
	if got != want {
		t.Errorf("帶入的是 %+v，要 %+v", got, want)
	}
}

func TestMerchantNeverUsedPrefillsNothing(t *testing.T) {
	t.Parallel()
	if got := rules.MerchantPrefill("dintaifung", merchantSettings(dintaifung)); got != (rules.Prefill{}) {
		t.Errorf("帶入的是 %+v，要都是空的", got)
	}
}

func dinnerRecorded(t *testing.T) rules.Ledger {
	t.Helper()
	e := dinnerAt("dintaifung")
	e.Date = "2026-11-10"
	_, l := send(t, ledgerOf(t, merchantSettings(dintaifung, rules.Merchant{ID: "familymart", Name: "全家"})), rules.NewTransaction{TxID: "tx-1", Entry: e})
	return l
}

func TestDeletedTransactionKeepsItsMerchant(t *testing.T) {
	t.Parallel()
	_, l := send(t, dinnerRecorded(t), rules.DeleteTransaction{TxID: "tx-1"})
	if got, _ := l.Transaction("tx-1"); got.MerchantID == nil || *got.MerchantID != "dintaifung" {
		t.Errorf("merchant_id 是 %v，要 dintaifung", got.MerchantID)
	}
}

func TestPrefillSkipsArchivedSubcategoryAndPaymentAccount(t *testing.T) {
	t.Parallel()
	s := merchantSettings(rules.Merchant{ID: "dintaifung", Name: "鼎泰豐", Last: rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}})
	s.Subcategories = slices.Clone(s.Subcategories)
	for i := range s.Subcategories {
		s.Subcategories[i].Archived = s.Subcategories[i].ID == "dinner"
	}
	for i := range s.PaymentAccounts {
		s.PaymentAccounts[i].Archived = s.PaymentAccounts[i].ID == "esun"
	}
	want := rules.Prefill{Item: "小籠包"}
	if got := rules.MerchantPrefill("dintaifung", s); got != want {
		t.Errorf("帶入的是 %+v，要 %+v", got, want)
	}
}

func TestMerchantLastPrefersLiveTransactionsOverTheStoredRecord(t *testing.T) {
	t.Parallel()
	stored := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Item: "小籠包"}
	live := rules.Prefill{SubcategoryID: "lunch", PaymentAccountID: "cash", PaymentMethod: rules.MethodCash, Item: "炒飯"}
	s := merchantSettings(rules.Merchant{ID: "dintaifung", Name: "鼎泰豐", Last: stored})
	cases := map[string]struct {
		merchantID string
		live       map[string]rules.Prefill
		want       rules.Prefill
	}{
		"有活交易時用活交易":     {"dintaifung", map[string]rules.Prefill{"dintaifung": live}, live},
		"活交易都刪了就沒有上次":   {"dintaifung", map[string]rules.Prefill{"familymart": live}, rules.Prefill{}},
		"活交易是空的也不用店家列":  {"dintaifung", map[string]rules.Prefill{}, rules.Prefill{}},
		"沒有查活交易時用店家列":   {"dintaifung", nil, stored},
		"店家不存在，即使活交易裡有": {"no-such-merchant", map[string]rules.Prefill{"no-such-merchant": live}, rules.Prefill{}},
		"店家不存在，也沒有查活交易": {"no-such-merchant", nil, rules.Prefill{}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := rules.MerchantLast(c.merchantID, s, c.live); got != c.want {
				t.Errorf("上次是 %+v，要 %+v", got, c.want)
			}
			if got := rules.MerchantPrefillWith(c.merchantID, s, c.live); got != c.want {
				t.Errorf("帶入的是 %+v，要 %+v", got, c.want)
			}
		})
	}
}

func TestMerchantLastKeepsArchivedReferencesThatPrefillDrops(t *testing.T) {
	t.Parallel()
	last := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Item: "小籠包"}
	live := map[string]rules.Prefill{"dintaifung": last}
	cases := map[string]struct {
		change func(*rules.Settings)
		want   rules.Prefill
	}{
		"子類別封存": {
			func(s *rules.Settings) { s.Subcategories = archivedSub(s.Subcategories, "dinner") },
			rules.Prefill{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Item: "小籠包"},
		},
		"主類別封存": {
			func(s *rules.Settings) {
				s.Categories = slices.Clone(s.Categories)
				for i := range s.Categories {
					s.Categories[i].Archived = s.Categories[i].ID == subDinner.CategoryID
				}
			},
			rules.Prefill{PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Item: "小籠包"},
		},
		"付款帳戶封存，付款方式也不帶": {
			func(s *rules.Settings) {
				for i := range s.PaymentAccounts {
					s.PaymentAccounts[i].Archived = s.PaymentAccounts[i].ID == "esun"
				}
			},
			rules.Prefill{SubcategoryID: "dinner", Item: "小籠包"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := merchantSettings(dintaifung)
			c.change(&s)
			if got := rules.MerchantLast("dintaifung", s, live); got != last {
				t.Errorf("上次是 %+v，要 %+v", got, last)
			}
			if got := rules.MerchantPrefillWith("dintaifung", s, live); got != c.want {
				t.Errorf("帶入的是 %+v，要 %+v", got, c.want)
			}
		})
	}
}

func archivedSub(subs []rules.Subcategory, id string) []rules.Subcategory {
	out := slices.Clone(subs)
	for i := range out {
		out[i].Archived = out[i].ID == id
	}
	return out
}

func TestMerchantPrefillKeepsOnlyAPaymentMethodTheAccountAllows(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		accountID   string
		method      rules.PaymentMethod
		wantAccount string
		wantMethod  rules.PaymentMethod
	}{
		{"銀行帳戶刷卡", "esun", rules.MethodCard, "esun", rules.MethodCard},
		{"銀行帳戶匯款", "esun", rules.MethodRemit, "esun", rules.MethodRemit},
		{"銀行帳戶電子支付", "esun", rules.MethodEPay, "esun", rules.MethodEPay},
		{"現金帳戶用現金", "cash", rules.MethodCash, "cash", rules.MethodCash},
		{"電子票證帳戶感應", "easycard", rules.MethodTap, "easycard", rules.MethodTap},
		{"收入沒有付款方式，不補", "esun", "", "esun", ""},
		{"現金帳戶不能刷卡，清掉而不改成現金", "cash", rules.MethodCard, "cash", ""},
		{"銀行帳戶不能感應，清掉而不改成刷卡", "esun", rules.MethodTap, "esun", ""},
		{"不認得的付款方式", "esun", "barter", "esun", ""},
		{"投資帳戶", "broker", rules.MethodCard, "", ""},
		{"付款帳戶不存在", "no-such-account", rules.MethodCard, "", ""},
		{"沒有付款帳戶", "", rules.MethodCash, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			live := map[string]rules.Prefill{"dintaifung": {SubcategoryID: "dinner", PaymentAccountID: c.accountID, PaymentMethod: c.method, Item: "小籠包"}}
			want := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: c.wantAccount, PaymentMethod: c.wantMethod, Item: "小籠包"}
			if got := rules.MerchantPrefillWith("dintaifung", merchantSettings(dintaifung), live); got != want {
				t.Errorf("帶入的是 %+v，要 %+v", got, want)
			}
		})
	}
}

func TestMerchantNameMustBeUnique(t *testing.T) {
	t.Parallel()
	err := assemble(merchantLedger(t), rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf-2", Name: " 鼎泰豐 "}})
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「鼎泰豐」的店家")
}

func TestRenamingAMerchantKeepsItsPrefill(t *testing.T) {
	t.Parallel()
	used := rules.Merchant{ID: "dintaifung", Name: "鼎泰豐", Last: rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}}
	_, l := send(t, ledgerOf(t, merchantSettings(used)), rules.SaveMerchant{Merchant: rules.Merchant{ID: "dintaifung", Name: "鼎泰豐信義店"}})
	want := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}
	if got := rules.MerchantPrefill("dintaifung", l.Settings()); got != want {
		t.Errorf("帶入的是 %+v，要 %+v", got, want)
	}
}

func TestEditingAnOldTransactionKeepsTheMerchantPrefill(t *testing.T) {
	t.Parallel()
	l := dinnerRecorded(t)
	_, l = send(t, l, rules.NewTransaction{TxID: "tx-2", Entry: rules.Expense{Date: "2026-11-11", Item: "午餐", MerchantID: "dintaifung",
		SubcategoryID: "lunch", PaymentAccountID: "cash", Amount: 200, Currency: "TWD"}})
	e := dinnerAt("dintaifung")
	e.Date, e.Note = "2026-11-10", "補備註"
	commit, l := send(t, l, rules.EditTransaction{TxID: "tx-1", Entry: e})
	if len(commit.Rows.Merchants) != 0 {
		t.Errorf("送出了店家列 %+v，要沒有", commit.Rows.Merchants)
	}
	if got := rules.MerchantPrefill("dintaifung", l.Settings()); got.SubcategoryID != "lunch" {
		t.Errorf("帶入的是 %+v，要仍是午餐", got)
	}
}

func TestMerchantLastKeepsUnreadAndEmptyApartInJSON(t *testing.T) {
	t.Parallel()
	for name, last := range map[string]map[string]rules.Prefill{
		"沒有讀過": nil,
		"沒有交易": {},
		"有交易":  {"dintaifung": {SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Item: "小籠包"}},
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(rules.MerchantTagUses{MerchantLast: last})
			if err != nil {
				t.Fatal(err)
			}
			var got rules.MerchantTagUses
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.MerchantLast, last) {
				t.Errorf("來回後是 %#v，要 %#v", got.MerchantLast, last)
			}
		})
	}
}
