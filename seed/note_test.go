package seed_test

import (
	"testing"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

func withNote(t *testing.T, tx rules.StoredTransaction) (rules.Entry, bool) {
	t.Helper()
	e, err := rules.Decode(tx)
	if err != nil {
		t.Fatal(err)
	}
	switch e := e.(type) {
	case rules.Expense:
		e.Note = "只改備註"
		return e, e.Currency != rules.HomeCurrency
	case rules.Transfer:
		e.Note = "只改備註"
		return e, true
	}
	return nil, false
}

func TestChangingOnlyTheNoteOfAForeignTransactionKeepsItsHomeAmountInThePreview(t *testing.T) {
	d := defaults(t)
	l := rules.NewLedger(0, rules.Settings{Categories: d.Categories, Subcategories: d.Subcategories, Tags: d.Tags})
	reqs := build(t)
	for i, r := range reqs {
		l = l.Apply(r.Commit, i+1)
	}
	checked := 0
	for id := range merged(reqs).postings {
		tx, _ := l.Transaction(id)
		if tx.DeletedAt != nil {
			continue
		}
		e, ok := withNote(t, tx)
		if !ok {
			continue
		}
		checked++
		p, err := syncer.NewPreview(l.Settings(), syncer.Submission{ID: "x", Changes: []rules.Change{
			rules.EditTransaction{TxID: id, Entry: e, SeenVersion: tx.Version},
		}}, tx)
		if err != nil {
			t.Errorf("%s %s 不能改備註：%v", tx.Date, tx.Item, err)
			continue
		}
		after := p.Month(syncer.Month{Transactions: []rules.StoredTransaction{tx}}, tx.Date[:len("2006-01")]).Transactions[0]
		for i, posting := range tx.Postings {
			if after.Postings[i].Amount != posting.Amount {
				t.Errorf("%s %s 的台幣金額 %d 變成 %d", tx.Date, tx.Item, posting.Amount, after.Postings[i].Amount)
			}
		}
	}
	if checked == 0 {
		t.Error("種子資料沒有外幣交易")
	}
}
