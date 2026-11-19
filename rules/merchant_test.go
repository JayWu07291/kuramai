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

// merchantInput 是記一筆 entry 的送出，帳本有主類別、子類別和店家鼎泰豐。
func merchantInput(entry rules.Entry) rules.CommitInput {
	in := categoryInput(rules.NewTransaction{TxID: "tx-1", Entry: entry})
	in.History.MonthTransactions = map[string][]rules.StoredTransaction{"2026-11": {}}
	in.History.Merchants = []rules.Merchant{dintaifung}
	return in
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

func merchantOf(t *testing.T, commit rules.Commit) *string {
	t.Helper()
	if len(commit.Rows.Transactions) != 1 {
		t.Fatalf("交易列有 %d 筆，要 1 筆", len(commit.Rows.Transactions))
	}
	return commit.Rows.Transactions[0].MerchantID
}

func TestExpenseAndIncomeCanHaveAMerchant(t *testing.T) {
	cases := map[string]rules.Entry{"支出": dinnerAt("dintaifung"), "收入": salaryFrom("dintaifung")}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			commit, err := rules.AssembleCommit(merchantInput(e))
			if err != nil {
				t.Fatal(err)
			}
			if got := merchantOf(t, commit); got == nil || *got != "dintaifung" {
				t.Errorf("merchant_id 是 %v，要 dintaifung", got)
			}
		})
	}
}

func TestExpenseAndIncomeCanHaveNoMerchant(t *testing.T) {
	cases := map[string]rules.Entry{"支出": dinnerAt(""), "收入": salaryFrom("")}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			commit, err := rules.AssembleCommit(merchantInput(e))
			if err != nil {
				t.Fatal(err)
			}
			if got := merchantOf(t, commit); got != nil {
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
			_, err := rules.AssembleCommit(merchantInput(e))
			assertInputError(t, err, rules.CodeInvalidMerchant, "轉帳和兌換沒有店家")
		})
	}
}

func TestMerchantMustExist(t *testing.T) {
	_, err := rules.AssembleCommit(merchantInput(dinnerAt("no-such-merchant")))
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
			commit, err := rules.AssembleCommit(merchantInput(c.entry))
			if err != nil {
				t.Fatal(err)
			}
			if got := commit.Rows.Transactions[0].Item; got != c.want {
				t.Errorf("品項是 %q，要 %q", got, c.want)
			}
		})
	}
}

// afterCommit 是送出 commit 以後的店家：把送出的店家列換進 merchants。
func afterCommit(merchants []rules.Merchant, commit rules.Commit) []rules.Merchant {
	out := append([]rules.Merchant{}, merchants...)
	for _, r := range commit.Rows.Merchants {
		m := rules.Merchant{ID: r.ID, Name: r.Name}
		if r.LastSubcategoryID != nil {
			m.Last.SubcategoryID = *r.LastSubcategoryID
		}
		if r.LastPaymentAccountID != nil {
			m.Last.PaymentAccountID = *r.LastPaymentAccountID
		}
		if r.LastItem != nil {
			m.Last.Item = *r.LastItem
		}
		replaced := false
		for i := range out {
			if out[i].ID == m.ID {
				out[i], replaced = m, true
			}
		}
		if !replaced {
			out = append(out, m)
		}
	}
	return out
}

func TestChoosingAMerchantPrefillsLastSubcategoryAccountAndItem(t *testing.T) {
	in := merchantInput(dinnerAt("dintaifung"))
	commit, err := rules.AssembleCommit(in)
	if err != nil {
		t.Fatal(err)
	}
	in.History.Merchants = afterCommit(in.History.Merchants, commit)
	got := rules.MerchantPrefill("dintaifung", in.History)
	want := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}
	if got != want {
		t.Errorf("帶入的是 %+v，要 %+v", got, want)
	}
}

func TestMerchantNeverUsedPrefillsNothing(t *testing.T) {
	if got := rules.MerchantPrefill("dintaifung", merchantInput(dinnerAt("")).History); got != (rules.Prefill{}) {
		t.Errorf("帶入的是 %+v，要都是空的", got)
	}
}

// storedDinnerAt 是讀到的一筆在鼎泰豐的晚餐。
func storedDinnerAt() rules.StoredTransaction {
	return rules.StoredTransaction{
		TransactionRow: rules.TransactionRow{ID: "tx-1", Kind: "expense", Date: "2026-11-10", Item: "小籠包", MerchantID: ptr("dintaifung"), PaymentMethod: ptr(rules.MethodCard), CreatedAt: "2026-11-10T12:00:00Z", UpdatedAt: "2026-11-10T12:00:00Z", Input: rules.InputOf(rules.Expense{Date: "2026-11-10", Item: "小籠包", MerchantID: "dintaifung", SubcategoryID: "dinner", PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 800, Currency: "TWD"})},
		Version:        1,
		Postings:       []rules.StoredPosting{{SubcategoryID: ptr("dinner"), Amount: 800}, {PaymentAccountID: ptr("esun"), Amount: -800}},
	}
}

// changeStored 是對 storedDinnerAt 的一個修改，帳本有它、店家鼎泰豐和全家。
func changeStored(c rules.Change) rules.CommitInput {
	in := merchantInput(dinnerAt(""))
	in.Changes = []rules.Change{c}
	in.History.MonthTransactions["2026-11"] = []rules.StoredTransaction{storedDinnerAt()}
	in.History.Merchants = append(in.History.Merchants, rules.Merchant{ID: "familymart", Name: "全家"})
	return in
}

func TestDeletedTransactionKeepsItsMerchant(t *testing.T) {
	commit, err := rules.AssembleCommit(changeStored(rules.DeleteTransaction{Before: storedDinnerAt()}))
	if err != nil {
		t.Fatal(err)
	}
	if got := merchantOf(t, commit); got == nil || *got != "dintaifung" {
		t.Errorf("merchant_id 是 %v，要 dintaifung", got)
	}
}

func TestChangingTheMerchantIsAudited(t *testing.T) {
	e := dinnerAt("familymart")
	e.Date = "2026-11-10"
	commit, err := rules.AssembleCommit(changeStored(rules.EditTransaction{Before: storedDinnerAt(), Entry: e}))
	if err != nil {
		t.Fatal(err)
	}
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

// merchantExample 是送出範例 api-examples/commit-request-merchant.json 的修改：在送出範例和設定範例之後，
// 在鼎泰豐刷玉山的卡吃午餐 800 元，品項不填。
func merchantExample(t *testing.T) rules.CommitInput {
	in := categoryInput(rules.NewTransaction{TxID: "5e8a1c3f-2b7d-4e9a-8c6f-1d3b5a7e9c20", Entry: rules.Expense{
		Date: "2026-11-12", MerchantID: "dintaifung", SubcategoryID: "lunch",
		PaymentAccountID: "esun", PaymentMethod: rules.MethodCard, Amount: 800, Currency: "TWD",
	}})
	in.History.MonthTransactions = map[string][]rules.StoredTransaction{"2026-11": {storedLunch(t)}}
	in.History.Merchants = []rules.Merchant{dintaifung}
	in.Now = time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	return in
}

func TestAssembledMerchantCommitMatchesMerchantRequestExample(t *testing.T) {
	commit, err := rules.AssembleCommit(merchantExample(t))
	if err != nil {
		t.Fatal(err)
	}
	want := readExample(t, "commit-request-merchant.json")
	delete(want, "commitId")
	delete(want, "ledgerVersion")
	if got := asJSON(t, commit); !reflect.DeepEqual(got, want) {
		data, _ := json.MarshalIndent(commit, "", "  ")
		t.Errorf("送出的內容和範例不同，收到：\n%s", data)
	}
}

func TestPrefillSkipsArchivedSubcategoryAndPaymentAccount(t *testing.T) {
	h := merchantInput(dinnerAt("")).History
	h.Merchants = []rules.Merchant{{ID: "dintaifung", Name: "鼎泰豐", Last: rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}}}
	h.Subcategories = slices.Clone(h.Subcategories)
	for i := range h.Subcategories {
		h.Subcategories[i].Archived = h.Subcategories[i].ID == "dinner"
	}
	for i := range h.PaymentAccounts {
		h.PaymentAccounts[i].Archived = h.PaymentAccounts[i].ID == "esun"
	}
	want := rules.Prefill{Item: "小籠包"}
	if got := rules.MerchantPrefill("dintaifung", h); got != want {
		t.Errorf("帶入的是 %+v，要 %+v", got, want)
	}
}

func TestMerchantNameMustBeUnique(t *testing.T) {
	in := merchantInput(dinnerAt(""))
	in.Changes = []rules.Change{rules.SaveMerchant{Merchant: rules.Merchant{ID: "dtf-2", Name: " 鼎泰豐 "}}}
	_, err := rules.AssembleCommit(in)
	assertInputError(t, err, rules.CodeDuplicateName, "已經有叫「鼎泰豐」的店家")
}

func TestRenamingAMerchantKeepsItsPrefill(t *testing.T) {
	in := merchantInput(dinnerAt(""))
	in.History.Merchants = []rules.Merchant{{ID: "dintaifung", Name: "鼎泰豐", Last: rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}}}
	in.Changes = []rules.Change{rules.SaveMerchant{Merchant: rules.Merchant{ID: "dintaifung", Name: "鼎泰豐信義店"}}}
	commit, err := rules.AssembleCommit(in)
	if err != nil {
		t.Fatal(err)
	}
	in.History.Merchants = afterCommit(in.History.Merchants, commit)
	want := rules.Prefill{SubcategoryID: "dinner", PaymentAccountID: "esun", Item: "小籠包"}
	if got := rules.MerchantPrefill("dintaifung", in.History); got != want {
		t.Errorf("帶入的是 %+v，要 %+v", got, want)
	}
}

func TestEditingAnOldTransactionKeepsTheMerchantPrefill(t *testing.T) {
	e := dinnerAt("dintaifung")
	e.Date, e.Note = "2026-11-10", "補備註"
	in := changeStored(rules.EditTransaction{Before: storedDinnerAt(), Entry: e})
	in.History.Merchants[0].Last = rules.Prefill{SubcategoryID: "lunch", PaymentAccountID: "cash", Item: "午餐"}
	commit, err := rules.AssembleCommit(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.Rows.Merchants) != 0 {
		t.Errorf("送出了店家列 %+v，要沒有", commit.Rows.Merchants)
	}
}
