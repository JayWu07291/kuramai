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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	e := expense("2026-11-11", "lunch", "esun", 180)
	e.TagIDs = []string{"trip", "trip"}
	got := tagsOf(t, decoded(t, sentTransaction(t, taggedLedger(t), "tx", e)))
	if want := []string{"trip"}; !reflect.DeepEqual(got, want) {
		t.Errorf("標籤是 %v，要 %v", got, want)
	}
}

func TestTheCommitWritesTheFullTagListOfAnEditedTransaction(t *testing.T) {
	t.Parallel()
	e := expense("2026-11-11", "lunch", "esun", 180)
	e.TagIDs = []string{"trip"}
	_, l := send(t, taggedLedger(t), newTx("tx", e))
	e.TagIDs = nil
	c, _ := send(t, l, rules.EditTransaction{TxID: "tx", Entry: e})
	if got, ok := c.Rows.TxTags["tx"]; !ok || len(got) != 0 {
		t.Errorf("tx_tags 是 %v（有 %v），要清成空的", got, ok)
	}
}
