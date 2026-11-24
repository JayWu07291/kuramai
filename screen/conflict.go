package screen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/JayWu07291/kuramai/syncer"
)

type ConflictField struct {
	Label        string
	Mine, Theirs string
	Differs      bool
}

type Conflict struct {
	Title                string
	MineNote, TheirsNote string
	Fields               []ConflictField
	Remaining            string
}

const (
	deletingNote = "刪除這筆交易"
	deletedNote  = "別台已刪除這筆交易"
)

func (a *App) conflicts() []*Outgoing {
	var out []*Outgoing
	for _, o := range a.outgoing {
		if o.state == outgoingFailed && o.Conflict {
			out = append(out, o)
		}
	}
	return out
}

func (a *App) Conflict() (Conflict, bool) {
	all := a.conflicts()
	if len(all) == 0 {
		return Conflict{}, false
	}
	o := all[0]
	s := a.settingsOf(o)
	c := Conflict{Title: o.Title}
	if n := len(all) - 1; n > 0 {
		c.Remaining = fmt.Sprintf("還有 %d 筆要選", n)
	}
	var mine, theirs []labeled
	switch m := o.submission.Changes[0].(type) {
	case rules.EditTransaction:
		mine = fieldsOf(m.Entry, s)
	case rules.NewTransaction:
		mine = fieldsOf(m.Entry, s)
	case rules.DeleteTransaction:
		c.MineNote = deletingNote
	}
	if o.theirs.DeletedAt != nil {
		c.TheirsNote = deletedNote
	} else if e, err := rules.Decode(o.theirs); err == nil {
		theirs = fieldsOf(e, s)
	}
	c.Fields = alongside(mine, theirs, c.MineNote == "" && c.TheirsNote == "")
	return c, true
}

func (a *App) settingsOf(o *Outgoing) rules.Settings {
	if len(o.entry.settings.PaymentAccounts) > 0 {
		return o.entry.settings
	}
	return a.homeBase.Settings
}

func (a *App) KeepMine() (syncer.Submission, bool) {
	all := a.conflicts()
	if len(all) == 0 {
		return syncer.Submission{}, false
	}
	o := all[0]
	it, ok, err := a.queue.KeepMine(o.txID)
	if err != nil {
		o.Error = "保留不了：" + errorText(err)
		return syncer.Submission{}, false
	}
	if !ok {
		a.remove(o)
		a.Home.reopen()
		a.Accounts.reopen()
		a.redraw()
		return syncer.Submission{}, false
	}
	o.submission, o.txID, o.seen = it.Submission(), it.TxID(), nil
	if o.theirs.DeletedAt == nil {
		o.seen = []rules.StoredTransaction{o.theirs}
	}
	if added, ok := it.Change.(rules.NewTransaction); ok {
		if e, err := queuedEntry(added.TxID, 0, added.Entry, a.settingsOf(o)); err == nil {
			e.original = nil
			o.entry = *e
		}
	}
	if p, err := syncer.NewPreview(a.settingsOf(o), o.submission, o.seen...); err == nil {
		o.preview = p
	}
	o.state, o.Error, o.Conflict, o.theirs = outgoingSending, "", false, rules.StoredTransaction{}
	if !a.online {
		o.state = outgoingQueued
	}
	a.redraw()
	return o.submission, a.online
}

func (a *App) KeepTheirs() {
	all := a.conflicts()
	if len(all) == 0 {
		return
	}
	o := all[0]
	if err := a.queue.KeepTheirs(o.txID); err != nil {
		o.Error = "丟棄不了：" + errorText(err)
		return
	}
	a.remove(o)
	a.Home.reopen()
	a.Accounts.reopen()
	a.redraw()
}

type labeled struct{ label, value string }

var fieldOrder = []string{
	"種類", "交易日", "品項", "店家", "子類別",
	"付款帳戶", "存入帳戶", "轉出帳戶", "轉入帳戶", "帳戶", "付款方式",
	"金額", "實際台幣金額", "轉入金額", "實際金額", "原幣金額", "標籤", "備註",
}

func alongside(mine, theirs []labeled, mark bool) []ConflictField {
	var out []ConflictField
	for _, label := range fieldOrder {
		m, inMine := valueOf(mine, label)
		t, inTheirs := valueOf(theirs, label)
		if !inMine && !inTheirs {
			continue
		}
		out = append(out, ConflictField{Label: label, Mine: m, Theirs: t, Differs: mark && m != t})
	}
	return out
}

func valueOf(fields []labeled, label string) (string, bool) {
	i := slices.IndexFunc(fields, func(f labeled) bool { return f.label == label })
	if i < 0 {
		return "", false
	}
	return fields[i].value, true
}

var kindNames = map[rules.Kind]string{
	rules.KindExpense: "支出", rules.KindIncome: "收入", rules.KindTransfer: "轉帳",
	rules.KindCashCount: "現金盤點", rules.KindOpeningBalance: "期初餘額",
}

func fieldsOf(e rules.Entry, s rules.Settings) []labeled {
	n := namesOf(s)
	kind, _ := syncer.KindOf(e)
	out := []labeled{{"種類", kindNames[kind]}}
	add := func(label, value string) {
		if value != "" {
			out = append(out, labeled{label, value})
		}
	}
	account := func(id string) string {
		if a, ok := n.accounts[id]; ok {
			return a.Name
		}
		return id
	}
	switch e := e.(type) {
	case rules.Expense:
		add("交易日", e.Date)
		add("品項", e.Item)
		add("店家", n.merchants[e.MerchantID])
		add("子類別", subcategoryName(s, e.SubcategoryID))
		add("付款帳戶", account(e.PaymentAccountID))
		add("付款方式", e.PaymentMethod.Label())
		add("金額", FormatAmount(e.Amount, e.Currency))
		if e.HomeAmount != 0 {
			add("實際台幣金額", FormatAmount(e.HomeAmount, rules.HomeCurrency))
		}
		add("標籤", tagNames(s, e.TagIDs))
		add("備註", e.Note)
	case rules.Income:
		add("交易日", e.Date)
		add("品項", e.Item)
		add("店家", n.merchants[e.MerchantID])
		add("子類別", subcategoryName(s, e.SubcategoryID))
		add("存入帳戶", account(e.PaymentAccountID))
		add("金額", FormatAmount(e.Amount, e.Currency))
		add("標籤", tagNames(s, e.TagIDs))
		add("備註", e.Note)
	case rules.Transfer:
		from, to := n.accounts[e.FromAccountID], n.accounts[e.ToAccountID]
		add("交易日", e.Date)
		add("品項", e.Item)
		add("店家", n.merchants[e.MerchantID])
		add("轉出帳戶", account(e.FromAccountID))
		add("轉入帳戶", account(e.ToAccountID))
		add("金額", FormatAmount(e.Amount, from.Currency))
		if e.ToAmount != 0 {
			add("轉入金額", FormatAmount(e.ToAmount, to.Currency))
		}
		add("標籤", tagNames(s, e.TagIDs))
		add("備註", e.Note)
	case rules.CashCount:
		add("交易日", e.Date)
		add("帳戶", account(e.PaymentAccountID))
		add("實際金額", FormatAmount(e.ActualAmount, n.accounts[e.PaymentAccountID].Currency))
	case rules.OpeningBalance:
		add("交易日", e.Date)
		add("帳戶", account(e.PaymentAccountID))
		add("金額", FormatAmount(e.Amount, rules.HomeCurrency))
		if e.OrigAmount != 0 {
			add("原幣金額", FormatAmount(e.OrigAmount, n.accounts[e.PaymentAccountID].Currency))
		}
	}
	return out
}

func subcategoryName(s rules.Settings, id string) string {
	if i := slices.IndexFunc(s.Subcategories, func(c rules.Subcategory) bool { return c.ID == id }); i >= 0 {
		return s.Subcategories[i].Name
	}
	return id
}

func tagNames(s rules.Settings, ids []string) string {
	var out []string
	for _, id := range ids {
		name := id
		if i := slices.IndexFunc(s.Tags, func(t rules.Tag) bool { return t.ID == id }); i >= 0 {
			name = s.Tags[i].Name
		}
		out = append(out, name)
	}
	return strings.Join(out, "、")
}
