package screen

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type AccountAction int

const (
	ActionCount AccountAction = iota
	ActionTransfer
	ActionExchange
	ActionTopUp
	ActionBuy
	ActionSell
)

var accountActionLabels = map[AccountAction]string{
	ActionCount: "盤點", ActionTransfer: "轉帳", ActionExchange: "兌換", ActionTopUp: "加值", ActionBuy: "買進", ActionSell: "賣出",
}

func (x AccountAction) Label() string { return accountActionLabels[x] }

type AccountMonth struct {
	Month, Head string
	Total       Money
	Rows        []HomeRow
}

type AccountPage struct {
	ID, Name   string
	Kind       rules.AccountKind
	Currency   string
	Archived   bool
	Label, Big string
	Small      string
	Actions    []AccountAction
	Ready      bool
	Months     []AccountMonth
	Error      string
}

func (a *App) AccountPageID() string { return a.AccountsState.accountPageID.Get() }

func (a *App) OpenAccount(id string) {
	if _, ok := a.accountSummary(id); !ok {
		return
	}
	a.ledger.accountAt = coverage{}
	a.AccountsState.accountPageID.Set(id)
	a.AccountsState.detailError = ""
	if d := a.AccountsState.AccountDetail.Peek(); d != nil && d.Summary.Account.ID != id {
		a.AccountsState.AccountDetail.Set(nil)
	}
	a.buildAccountPage()
}

func (a *App) CloseAccount() {
	a.AccountsState.accountPageID.Set("")
	a.AccountsState.AccountPage.Set(nil)
	a.AccountsState.AccountDetail.Set(nil)
}

func (a *App) SetAccountDetail(data view.AccountDetailData) {
	if pageID := a.AccountsState.accountPageID.Peek(); pageID != "" && data.Summary.Account.ID != pageID {
		return
	}
	a.ledger.received(&a.ledger.accountAt)
	a.AccountsState.AccountDetail.Set(&data)
	a.AccountsState.detailError = ""
	a.buildAccountPage()
	a.refreshOpeningText()
}

func (a *App) AccountDetailFailed(id string, err error) {
	if id != a.AccountsState.accountPageID.Peek() || err == nil {
		return
	}
	a.ledger.failed(&a.ledger.accountAt)
	a.AccountsState.detailError = errorText(err)
	a.buildAccountPage()
}

func (a *App) buildAccountPage() {
	id := a.AccountsState.accountPageID.Peek()
	s, ok := a.accountSummary(id)
	d := a.AccountsState.AccountDetail.Peek()
	hasDetail := d != nil && d.Summary.Account.ID == id && a.AccountsState.detailError == ""
	if hasDetail {
		s, ok = d.Summary, true
	}
	if !ok {
		a.AccountsState.AccountPage.Set(nil)
		return
	}
	p := s.Account
	page := &AccountPage{ID: p.ID, Name: p.Name, Kind: p.Kind, Currency: p.Currency, Archived: p.Archived, Label: "餘額", Big: FormatAmount(s.Balance, p.Currency)}
	var small []string
	if rate, ok := a.AccountsState.rates.known[p.Currency]; ok && p.Currency != rules.HomeCurrency {
		small = append(small, aboutHome(s.Balance, p.Currency, a.AccountsState.rates.known)+"・今天的匯率 "+formatRate(rate))
	}
	if p.Kind == rules.AccountInvestment {
		page.Label = "投入的成本"
		if settle, ok := a.paymentAccount(p.SettlementAccountID); ok {
			small = append(small, "交割帳戶 "+settle.Name)
		}
	}
	if p.Archived {
		small = append(small, "已封存")
	}
	page.Small = strings.Join(small, "・")
	if !p.Archived {
		page.Actions = actionsOf(p)
	}
	page.Error = a.AccountsState.detailError
	if hasDetail {
		months, err := accountMonths(*d, p, namesOf(a.settingsBase.Peek()))
		page.Ready, page.Months = true, months
		if err != nil {
			page.Error = errorText(err)
		}
	}
	a.AccountsState.AccountPage.Set(page)
}

func actionsOf(p rules.PaymentAccount) []AccountAction {
	switch {
	case p.Kind == rules.AccountInvestment:
		return []AccountAction{ActionBuy, ActionSell}
	case p.Kind == rules.AccountICCard:
		return []AccountAction{ActionCount, ActionTopUp}
	case p.Currency != rules.HomeCurrency:
		return []AccountAction{ActionCount, ActionExchange}
	}
	return []AccountAction{ActionCount, ActionTransfer}
}

func accountMonths(d view.AccountDetailData, p rules.PaymentAccount, n names) ([]AccountMonth, error) {
	var out []AccountMonth
	for _, g := range d.MonthGroups {
		m := AccountMonth{Month: g.Month, Head: monthHead(g.Month), Total: monthTotal(g.MonthNet, p)}
		for _, tv := range g.Transactions {
			r, err := accountRowOf(tv.Row, p, n)
			if err != nil {
				return out, err
			}
			m.Rows = append(m.Rows, r)
		}
		out = append(out, m)
	}
	if d.OpeningRow == nil {
		return out, nil
	}
	o := d.OpeningRow.Row
	e, err := rules.DecodeRow(o, p.Currency)
	opening, ok := e.(rules.OpeningBalance)
	if err != nil || !ok {
		return out, err
	}
	row := HomeRow{Key: o.ID, Of: o.ID, Title: OpeningLabel(p.Kind), Detail: dayLabel(o.Date), Opening: true, Amount: bySymbol(opening.Amount, p.Currency)}
	month := MonthOf(o.Date)
	i := slices.IndexFunc(out, func(m AccountMonth) bool { return m.Month == month })
	if i < 0 {
		out = append(out, AccountMonth{Month: month, Head: monthHead(month)})
		slices.SortStableFunc(out, func(x, y AccountMonth) int { return cmp.Compare(y.Month, x.Month) })
		i = slices.IndexFunc(out, func(m AccountMonth) bool { return m.Month == month })
	}
	out[i].Rows = append(out[i].Rows, row)
	return out, nil
}

func monthHead(month string) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return month
	}
	return fmt.Sprintf("%d 年 %d 月", t.Year(), int(t.Month()))
}

func monthTotal(net int64, p rules.PaymentAccount) Money {
	if net == 0 {
		return Money{}
	}
	m := bySymbol(net, p.Currency)
	if p.Kind == rules.AccountInvestment {
		return m
	}
	return withTone(m, net)
}

func accountRowOf(t rules.TransactionRow, p rules.PaymentAccount, n names) (HomeRow, error) {
	day := dayLabel(t.Date)
	switch t.Kind {
	case rules.KindTransfer:
		row := HomeRow{Key: t.ID, TxID: t.ID, DeleteID: t.ID, Of: t.ID, Title: t.Item, Transfer: true, Recurring: t.RecurringID != nil}
		v := t.DeltaOn(p.ID)
		peerID, arrow := t.AccountID, "← "
		if t.AccountID == p.ID {
			peerID, arrow = "", "→ "
			if t.ToAccountID != nil {
				peerID = *t.ToAccountID
			}
		}
		peer := n.accounts[peerID]
		row.Detail = day + "・" + arrow + peer.Name
		row.Amount = bySymbol(v, p.Currency)
		if row.Title == "" {
			row.Title = "轉帳"
			if peer.Currency != p.Currency {
				row.Title = "兌換"
			}
		}
		if p.Kind == rules.AccountInvestment && t.SubcategoryID != nil && *t.SubcategoryID == rules.InvestGainLossID {
			row.HomeNote = "投資損益 " + FormatAmount(t.SubcatAmount, rules.HomeCurrency)
		}
		return row, nil
	case rules.KindCashCount:
		row := HomeRow{Key: t.ID, TxID: t.ID, DeleteID: t.ID, Of: t.ID, Title: "盤點"}
		row.Icon, row.Swatch = n.style(rules.UnrecordedExpenseID)
		if t.ActualAmount != nil {
			row.Detail = day + "・實際 " + FormatAmount(*t.ActualAmount, p.Currency)
		}
		row.Amount = bySymbol(t.AccountDelta, p.Currency)
		if t.AccountDelta == 0 {
			row.Amount = Money{Text: "差額 " + FormatAmount(0, p.Currency)}
		} else if p.Currency != rules.HomeCurrency {
			row.HomeNote = homeNote(t, -t.SubcatAmount)
		}
		return row, nil
	}
	rows, err := rowsOf(t, n)
	if err != nil || len(rows) == 0 {
		return HomeRow{}, err
	}
	row := rows[0]
	row.Detail = day
	return row, nil
}

func (a *App) AccountAct(x AccountAction) {
	p, ok := a.paymentAccount(a.AccountsState.accountPageID.Peek())
	if !ok || p.Archived {
		return
	}
	switch x {
	case ActionCount:
		a.OpenCashCount(p.ID)
	case ActionTransfer:
		a.openTransfer(p.ID, a.peerAccount(p, func(o rules.PaymentAccount) bool { return o.Currency == rules.HomeCurrency }), "")
	case ActionExchange:
		a.openTransfer(a.peerAccount(p, func(o rules.PaymentAccount) bool { return o.Currency == rules.HomeCurrency }), p.ID, "")
	case ActionTopUp:
		from := a.peerAccount(p, func(o rules.PaymentAccount) bool { return o.Currency == p.Currency && o.Kind != rules.AccountICCard })
		a.openTransfer(from, p.ID, "加值")
	case ActionBuy:
		a.openTransfer(p.SettlementAccountID, p.ID, "買進")
	case ActionSell:
		a.OpenSell(p.ID)
	}
}

func (a *App) peerAccount(p rules.PaymentAccount, fits func(rules.PaymentAccount) bool) string {
	accounts := a.paymentAccounts()
	slices.SortStableFunc(accounts, func(x, y rules.PaymentAccount) int {
		return cmp.Or(cmp.Compare(x.SortOrder, y.SortOrder), cmp.Compare(x.ID, y.ID))
	})
	for _, o := range accounts {
		if o.ID != p.ID && !o.Archived && o.Kind != rules.AccountInvestment && fits(o) {
			return o.ID
		}
	}
	return ""
}

func (a *App) openTransfer(from, to, item string) {
	e := newEntry(a.today.Peek(), a.EntryState.Preferences.Peek())
	e.apply(func(m *entryFSM, _ entryFacts) {
		m.kind = rules.KindTransfer
		m.account, m.toAccount = layer2Slot[string]{from, srcUser}, layer2Slot[string]{to, srcUser}
		m.item = layer2Slot[string]{item, srcUser}
	})
	a.openEntry(e)
}
