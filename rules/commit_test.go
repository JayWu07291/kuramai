package rules_test

import (
	"testing"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

// 一筆台幣午餐：鼎泰豐以外的例子都用這筆，和送出範例是同一筆交易。
func lunchInput() rules.CommitInput {
	return rules.CommitInput{
		Changes: []rules.Change{
			rules.NewExpense{
				TxID:             "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10",
				Date:             "2026-11-11",
				Item:             "午餐",
				SubcategoryID:    "lunch",
				PaymentAccountID: "cash",
				PaymentMethod:    rules.Cash,
				Amount:           180,
				Currency:         "TWD",
			},
		},
		Now: time.Date(2026, 11, 11, 12, 30, 0, 0, time.UTC),
	}
}

func TestNewTWDExpensePostingsSumToZero(t *testing.T) {
	commit, err := rules.AssembleCommit(lunchInput())
	if err != nil {
		t.Fatal(err)
	}
	postings := commit.Rows.Postings
	if len(postings) != 2 {
		t.Fatalf("分錄有 %d 筆，要 2 筆", len(postings))
	}
	var sum int64
	for _, p := range postings {
		sum += p.Amount
	}
	if sum != 0 {
		t.Errorf("分錄加總是 %d，要 0", sum)
	}
}

func TestAssembledCommitMatchesCommitRequestExample(t *testing.T) {
	commit, err := rules.AssembleCommit(lunchInput())
	if err != nil {
		t.Fatal(err)
	}
	want := readExample(t, "commit-request.json")
	// commitId 和 ledgerVersion 由同步套件填入，不是規則套件的輸出。
	delete(want, "commitId")
	delete(want, "ledgerVersion")
	assertShape(t, asJSON(t, commit), want)
}

func TestNewTransactionIsTargetWithNullVersion(t *testing.T) {
	commit, err := rules.AssembleCommit(lunchInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.Targets) != 1 {
		t.Fatalf("targets 有 %d 筆，要 1 筆", len(commit.Targets))
	}
	got := commit.Targets[0]
	if got.TxID != "0d9f3c1e-6b8a-4f6e-9c21-5a7e2b9d4f10" {
		t.Errorf("targets 的 txId 是 %q，要新增的交易", got.TxID)
	}
	if got.Version != nil {
		t.Errorf("新增的交易 version 是 %d，要 null", *got.Version)
	}
	if out := asJSON(t, commit); out["targets"].([]any)[0].(map[string]any)["version"] != nil {
		t.Error("JSON 中新增的交易 version 不是 null")
	}
}

func TestForeignCurrencyExpenseIsNotSupportedYet(t *testing.T) {
	in := lunchInput()
	e := in.Changes[0].(rules.NewExpense)
	e.Currency = "JPY"
	in.Changes = []rules.Change{e}
	if _, err := rules.AssembleCommit(in); err == nil {
		t.Error("外幣支出要回傳錯誤：換匯成本還沒移植，台幣金額會算錯")
	}
}
