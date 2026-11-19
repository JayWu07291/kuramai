package rules_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 測試用的店家：鼎泰豐，還沒有記過交易。
var dintaifung = rules.Merchant{ID: "dintaifung", Name: "鼎泰豐"}

// merchantSettings 是有主類別、子類別和店家 merchants 的設定。
func merchantSettings(merchants ...rules.Merchant) rules.Settings {
	s := testSettings()
	s.Categories, s.Subcategories, s.Merchants = allCategories, allSubs, merchants
	return s
}

// merchantLedger 是有主類別、子類別和店家鼎泰豐的記憶體帳本。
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

// recorded 在 merchantLedger 上送出 entry（交易 tx-1），回傳套用後記憶體帳本中的它。
func recorded(t *testing.T, entry rules.Entry) rules.StoredTransaction {
	t.Helper()
	_, l := send(t, merchantLedger(t), rules.NewTransaction{TxID: "tx-1", Entry: entry})
	tx, _ := l.Transaction("tx-1")
	return tx
}

func TestExpenseAndIncomeCanHaveAMerchant(t *testing.T) {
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
	cases := map[string]rules.Entry{"支出": dinnerAt(""), "收入": salaryFrom("")}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			if got := recorded(t, e).MerchantID; got != nil {
				t.Errorf("merchant_id 是 %q，要 null", *got)
			}
		})
	}
}

func TestTransferAndExchangeCannotHaveAMerchant(t *testing.T) {
	cases := map[string]rules.Transfer{
		"轉帳": {Date: "2026-11-08", Item: "ATM 提款", MerchantID: "dintaifung", FromAccountID: "esun", ToAccountID: "cash", Amount: 3000},
		"兌換": {Date: "2026-11-08", Item: "換匯", MerchantID: "dintaifung", FromAccountID: "esun", ToAccountID: "cash-jpy", Amount: 3000},
	}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			err := assemble(merchantLedger(t), rules.NewTransaction{TxID: "tx-1", Entry: e})
			assertInputError(t, err, rules.CodeInvalidMerchant, "轉帳和兌換沒有店家")
		})
	}
}

func TestMerchantMustExist(t *testing.T) {
	err := assemble(merchantLedger(t), rules.NewTransaction{TxID: "tx-1", Entry: dinnerAt("no-such-merchant")})
	assertInputError(t, err, rules.CodeInvalidMerchant, "找不到這個店家")
}

func TestEmptyItemIsSavedAsSubcategoryName(t *testing.T) {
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
	_, l := send(t, merchantLedger(t), rules.NewTransaction{TxID: "tx-1", Entry: dinnerAt("dintaifung")})
	got := rules.MerchantPrefill("dintaifung", l.Settings())
	want := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}
	if got != want {
		t.Errorf("帶入的是 %+v，要 %+v", got, want)
	}
}

func TestMerchantNeverUsedPrefillsNothing(t *testing.T) {
	if got := rules.MerchantPrefill("dintaifung", merchantSettings(dintaifung)); got != (rules.Prefill{}) {
		t.Errorf("帶入的是 %+v，要都是空的", got)
	}
}

// dinnerRecorded 是記憶體帳本：店家鼎泰豐和全家，tx-1 是 11/10 在鼎泰豐的晚餐（版本 1）。
func dinnerRecorded(t *testing.T) rules.Ledger {
	t.Helper()
	e := dinnerAt("dintaifung")
	e.Date = "2026-11-10"
	_, l := send(t, ledgerOf(t, merchantSettings(dintaifung, rules.Merchant{ID: "familymart", Name: "全家"})), rules.NewTransaction{TxID: "tx-1", Entry: e})
	return l
}

func TestDeletedTransactionKeepsItsMerchant(t *testing.T) {
	_, l := send(t, dinnerRecorded(t), rules.DeleteTransaction{TxID: "tx-1", SeenVersion: 1})
	if got, _ := l.Transaction("tx-1"); got.MerchantID == nil || *got.MerchantID != "dintaifung" {
		t.Errorf("merchant_id 是 %v，要 dintaifung", got.MerchantID)
	}
}

func TestChangingTheMerchantIsAudited(t *testing.T) {
	e := dinnerAt("familymart")
	e.Date = "2026-11-10"
	commit, _ := send(t, dinnerRecorded(t), rules.EditTransaction{TxID: "tx-1", Entry: e, SeenVersion: 1})
	var fields []string
	for _, r := range commit.Rows.AuditLog {
		fields = append(fields, r.Field)
		if r.Field == "merchantId" && (r.OldValue == nil || *r.OldValue != `"dintaifung"` || r.NewValue == nil || *r.NewValue != `"familymart"`) {
			t.Errorf("merchantId 的稽核紀錄是 %v → %v，要 \"dintaifung\" → \"familymart\"", r.OldValue, r.NewValue)
		}
	}
	if !slices.Equal(fields, []string{"merchantId"}) {
		t.Errorf("稽核紀錄的欄位是 %v，要只有 merchantId", fields)
	}
}

// 送出範例 api-examples/commit-request-merchant.json：在送出範例（午餐）之後，
// 在鼎泰豐刷玉山的卡吃午餐 800 元，品項不填。
func TestAssembledMerchantCommitMatchesMerchantRequestExample(t *testing.T) {
	_, l := sendInput(t, ledgerOf(t, merchantSettings(dintaifung)), lunchInput())
	commit, _ := sendInput(t, l, rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: "5e8a1c3f-2b7d-4e9a-8c6f-1d3b5a7e9c20", Entry: rules.Expense{
			Date: "2026-11-12", MerchantID: "dintaifung", SubcategoryID: "lunch",
			PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 800, Currency: "TWD",
		}}},
		Now:   time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC),
		Actor: "iphone",
	})
	want := readExample(t, "commit-request-merchant.json")
	delete(want, "commitId")
	delete(want, "ledgerVersion")
	if got := asJSON(t, commit); !reflect.DeepEqual(got, want) {
		data, _ := json.MarshalIndent(commit, "", "  ")
		t.Errorf("送出的內容和範例不同，收到：\n%s", data)
	}
}

func TestPrefillSkipsArchivedSubcategoryAndPaymentAccount(t *testing.T) {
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

func TestMerchantNameMustBeUnique(t *testing.T) {
	err := assemble(merchantLedger(t), rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf-2", Name: " 鼎泰豐 "}})
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「鼎泰豐」的店家")
}

func TestRenamingAMerchantKeepsItsPrefill(t *testing.T) {
	used := rules.Merchant{ID: "dintaifung", Name: "鼎泰豐", Last: rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}}
	_, l := send(t, ledgerOf(t, merchantSettings(used)), rules.SaveMerchant{Merchant: rules.Merchant{ID: "dintaifung", Name: "鼎泰豐信義店"}})
	want := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}
	if got := rules.MerchantPrefill("dintaifung", l.Settings()); got != want {
		t.Errorf("帶入的是 %+v，要 %+v", got, want)
	}
}

func TestEditingAnOldTransactionKeepsTheMerchantPrefill(t *testing.T) {
	l := dinnerRecorded(t)
	// 之後在鼎泰豐記了別的：偏好是午餐、現金。
	_, l = send(t, l, rules.NewTransaction{TxID: "tx-2", Entry: rules.Expense{Date: "2026-11-11", Item: "午餐", MerchantID: "dintaifung",
		SubcategoryID: "lunch", PaymentAccountID: "cash", Amount: 200, Currency: "TWD"}})
	e := dinnerAt("dintaifung")
	e.Date, e.Note = "2026-11-10", "補備註"
	commit, l := send(t, l, rules.EditTransaction{TxID: "tx-1", Entry: e, SeenVersion: 1})
	if len(commit.Rows.Merchants) != 0 {
		t.Errorf("送出了店家列 %+v，要沒有", commit.Rows.Merchants)
	}
	if got := rules.MerchantPrefill("dintaifung", l.Settings()); got.SubcategoryID != "lunch" {
		t.Errorf("帶入的是 %+v，要仍是午餐", got)
	}
}
