package rules_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func taggedLedger(t *testing.T) rules.Ledger {
	t.Helper()
	s := testSettings()
	s.Tags = []rules.Tag{{ID: "trip", Name: "旅行"}, {ID: "non-essential", Name: "非必要"}}
	return ledgerOf(t, s)
}

func taggedEntries() map[string]rules.Entry {
	tagged := expense("2026-11-11", "lunch", "esun", 180)
	tagged.TagIDs = []string{"trip", "non-essential"}
	return map[string]rules.Entry{
		"支出": tagged,
		"收入": rules.Income{Date: "2026-11-11", SubcategoryID: "salary", PaymentAccountID: "esun", Amount: 100, Currency: "TWD", TagIDs: []string{"trip", "non-essential"}},
		"轉帳": rules.Transfer{Date: "2026-11-11", FromAccountID: "esun", ToAccountID: "post", Amount: 100, TagIDs: []string{"trip", "non-essential"}},
	}
}

func tagsOf(t *testing.T, e rules.Entry) []string {
	t.Helper()
	switch e := e.(type) {
	case rules.Expense:
		return e.TagIDs
	case rules.Income:
		return e.TagIDs
	case rules.Transfer:
		return e.TagIDs
	}
	t.Fatalf("不是有標籤的交易：%T", e)
	return nil
}

func TestATransactionKeepsItsTags(t *testing.T) {
	for name, e := range taggedEntries() {
		t.Run(name, func(t *testing.T) {
			got := tagsOf(t, decoded(t, sentTransaction(t, taggedLedger(t), "tx", e)))
			if want := []string{"trip", "non-essential"}; !reflect.DeepEqual(got, want) {
				t.Errorf("標籤是 %v，要 %v", got, want)
			}
		})
	}
}

func TestATransactionTagMustExist(t *testing.T) {
	l := ledgerOf(t, testSettings())
	for name, e := range taggedEntries() {
		t.Run(name, func(t *testing.T) {
			err := assemble(l, rules.NewTransaction{TxID: "tx", Entry: e, CreatedAt: now})
			var input *rules.InputError
			if !errors.As(err, &input) || input.Code != rules.CodeInvalidTag {
				t.Errorf("錯誤是 %v，要 %s", err, rules.CodeInvalidTag)
			}
		})
	}
}

func TestATagIsKeptOnceWhenGivenTwice(t *testing.T) {
	e := expense("2026-11-11", "lunch", "esun", 180)
	e.TagIDs = []string{"trip", "trip"}
	got := tagsOf(t, decoded(t, sentTransaction(t, taggedLedger(t), "tx", e)))
	if want := []string{"trip"}; !reflect.DeepEqual(got, want) {
		t.Errorf("標籤是 %v，要 %v", got, want)
	}
}

func tagAudit(commit rules.Commit, field string) *rules.AuditRow {
	for _, row := range commit.Rows.AuditLog {
		if row.Field == field {
			return &row
		}
	}
	return nil
}

func TestTheAuditLogRecordsATransactionsTags(t *testing.T) {
	for name, e := range taggedEntries() {
		t.Run(name, func(t *testing.T) {
			commit, err := taggedLedger(t).Assemble(rules.AssembleInput{Changes: []rules.Change{rules.NewTransaction{TxID: "tx", Entry: e, CreatedAt: now}}, Now: now, Actor: "iphone"})
			if err != nil {
				t.Fatal(err)
			}
			row := tagAudit(commit, "tagIds")
			if row == nil || row.NewValue == nil || *row.NewValue != `["trip","non-essential"]` {
				t.Errorf("稽核紀錄是 %+v", row)
			}
		})
	}
}

func TestTheAuditLogOfATransactionWithoutTagsHasNoTags(t *testing.T) {
	commit, err := taggedLedger(t).Assemble(rules.AssembleInput{
		Changes: []rules.Change{rules.NewTransaction{TxID: "tx", Entry: expense("2026-11-11", "lunch", "esun", 180), CreatedAt: now}}, Now: now, Actor: "iphone",
	})
	if err != nil {
		t.Fatal(err)
	}
	if row := tagAudit(commit, "tagIds"); row != nil {
		t.Errorf("稽核紀錄是 %+v", row)
	}
}
