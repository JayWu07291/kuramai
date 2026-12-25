package screen

import (
	"slices"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type SaleTrial struct{ AccountDateKey }

type SellForm struct {
	AccountID      string
	SettlementID   string
	SettlementName string
	Proceeds, Cost *Calculator
	CostActive     *ui.Signal[bool]
	Date           *ui.Signal[string]
	Tried          *ui.Signal[bool]
	Change         *ui.Signal[FormChange]

	settled          *ui.Signal[string]
	originSettlement string
	txID             string
	ledger           *ui.Signal[view.ReadStamp]
	original         rules.Transfer
	costs            lookups[SaleTrial, saleCost]
}

type saleProblem int

const (
	saleFine saleProblem = iota
	saleNegativeCost
	saleCostTooHigh
)

type saleCost struct {
	cost int64
	err  string
}

const saleItem = "賣出"

func (f *SellForm) ProceedsLabel() string {
	if name := f.settled.Get(); name != "" {
		return "實收（存入 " + name + "）"
	}
	return "實收"
}

func (f *SellForm) settle(p rules.PaymentAccount) {
	f.SettlementID, f.SettlementName = p.ID, p.Name
	f.settled.Set(p.Name)
}

func (f *SellForm) keeps(p rules.PaymentAccount) bool {
	return !p.Archived || f.Editing() && (p.ID == f.original.FromAccountID || p.ID == f.original.ToAccountID)
}

func (a *App) settingsAccount(id string) (rules.PaymentAccount, bool) {
	accounts := a.settingsBase.Peek().PaymentAccounts
	if i := slices.IndexFunc(accounts, func(p rules.PaymentAccount) bool { return p.ID == id }); i >= 0 {
		return accounts[i], true
	}
	return rules.PaymentAccount{}, false
}

func (a *App) refreshSettlement() {
	f := a.AccountsState.SellForm.Peek()
	if f == nil {
		return
	}
	var settlement rules.PaymentAccount
	if p, ok := a.settingsAccount(f.AccountID); ok && p.Kind == rules.AccountInvestment && f.keeps(p) && p.SettlementAccountID == f.originSettlement {
		if s, ok := a.settingsAccount(p.SettlementAccountID); ok && f.keeps(s) {
			settlement = s
		}
	}
	f.settle(settlement)
}

func (f *SellForm) Editing() bool { return f.txID != "" }

func (f *SellForm) ChooseCost(on bool) { f.CostActive.Set(on) }

func (f *SellForm) Press(key CalcKey) {
	f.Tried.Set(false)
	if f.CostActive.Peek() {
		f.Cost.Press(key)
		return
	}
	f.Proceeds.Press(key)
}

func (f *SellForm) Trial() SaleTrial { return f.trial() }

func (f *SellForm) UnaskedTrial() SaleTrial {
	t := f.trial()
	if !f.costs.needs(t) {
		return SaleTrial{}
	}
	return t
}

func (f *SellForm) trial() SaleTrial {
	return SaleTrial{AccountDateKey{AccountID: f.AccountID, Date: f.Date.Get(), TxID: f.txID, Stamp: f.ledger.Get()}}
}

func (f *SellForm) available() (saleCost, bool) {
	return f.costs.get(f.trial())
}

func (f *SellForm) CostError() string {
	c, _ := f.available()
	return c.err
}

func (f *SellForm) costProblem() (saleProblem, int64) {
	cost, ok := settledAmount(f.Cost)
	if !ok || f.Cost.Blank() {
		return saleFine, 0
	}
	if cost < 0 {
		return saleNegativeCost, 0
	}
	if c, known := f.available(); known && c.err == "" && cost > c.cost {
		return saleCostTooHigh, c.cost
	}
	return saleFine, 0
}

func (f *SellForm) CostHint() (string, bool) {
	switch p, limit := f.costProblem(); {
	case p == saleNegativeCost:
		return "成本不能是負數", true
	case p == saleCostTooHigh && f.Tried.Get():
		return "不能大於賣出日的成本 " + FormatAmount(limit, rules.HomeCurrency), true
	}
	c, ok := f.available()
	if !ok || c.err != "" {
		return "", false
	}
	return "賣出日的成本 " + FormatAmount(c.cost, rules.HomeCurrency), false
}

func (f *SellForm) ProceedsProblem() string {
	if proceeds, ok := settledAmount(f.Proceeds); ok && !f.Proceeds.Blank() && proceeds < 0 {
		return "實收金額不能是負數"
	}
	return ""
}

func (f *SellForm) GainLoss() string {
	proceeds, okP := settledAmount(f.Proceeds)
	cost, okC := settledAmount(f.Cost)
	if !okP || !okC || f.Proceeds.Blank() || f.Cost.Blank() || f.ProceedsProblem() != "" {
		return Unknown
	}
	if p, _ := f.costProblem(); p != saleFine {
		return Unknown
	}
	return FormatAmount(proceeds-cost, rules.HomeCurrency)
}

func (a *App) OpenSell(accountID string) {
	p, ok := a.paymentAccount(accountID)
	if !ok || p.Kind != rules.AccountInvestment || p.Archived {
		return
	}
	a.AccountsState.SellForm.Set(a.sellFormOf(p, a.today.Peek()))
}

func (a *App) sellFormOf(p rules.PaymentAccount, date string) *SellForm {
	f := &SellForm{
		AccountID:        p.ID,
		SettlementID:     p.SettlementAccountID,
		originSettlement: p.SettlementAccountID,
		Date:             ui.NewSignal(date),
		CostActive:       ui.NewSignal(false),
		Tried:            ui.NewSignal(false),
		settled:          ui.NewSignal(""),
		Change:           ui.NewSignal(FormChange{}),
		ledger:           a.ledger.stamp,
		Proceeds:         newCalculator(rules.HomeCurrency),
		Cost:             newCalculator(rules.HomeCurrency),
		costs:            newLookups[SaleTrial, saleCost](),
	}
	if s, ok := a.paymentAccount(p.SettlementAccountID); ok {
		f.settle(s)
	}
	return f
}

func (a *App) openRecordedSale(tx rules.TransactionRow, t rules.Transfer) {
	p, ok := a.paymentAccount(t.FromAccountID)
	if !ok {
		return
	}
	f := a.sellFormOf(p, t.Date)
	f.txID, f.original = tx.ID, t
	f.CostActive.Set(true)
	f.Proceeds.setShowing(rules.HomeCurrency, t.ToAmount, false)
	f.Cost.setShowing(rules.HomeCurrency, t.Amount, false)
	a.AccountsState.SellForm.Set(f)
}

func (a *App) SellCostWanted() (SaleTrial, bool) {
	f := a.AccountsState.SellForm.Peek()
	if f == nil {
		return SaleTrial{}, false
	}
	t := ui.Untrack(f.trial)
	return t, f.costs.want(t)
}

func (a *App) SellCostRead(t SaleTrial, cost int64, err error) {
	f := a.AccountsState.SellForm.Peek()
	if f == nil || f.AccountID != t.AccountID || f.txID != t.TxID || t.Stamp != f.ledger.Peek() || a.ledger.retired.has(t.Stamp.StoreID) {
		return
	}
	c := saleCost{cost: cost}
	if err != nil {
		c = saleCost{err: errorText(err)}
	}
	f.costs.got(t, c)
}

func (a *App) SellSave(now time.Time) (Submission, bool) {
	f := a.AccountsState.SellForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	if equalsWhereWaiting(f.Proceeds, f.Cost) {
		return Submission{}, false
	}
	if !f.CostActive.Peek() && f.Cost.blankPeek() && !f.Proceeds.blankPeek() {
		f.CostActive.Set(true)
		return Submission{}, false
	}
	if f.Proceeds.blankPeek() || f.Cost.blankPeek() {
		return a.changeFailed(f.Change, "請輸入實收和賣掉的成本")
	}
	if f.SettlementID == "" {
		return a.changeFailed(f.Change, "沒有可用的交割帳戶，不能儲存賣出")
	}
	f.Tried.Set(true)
	if p, _ := f.costProblem(); p != saleFine || f.ProceedsProblem() != "" {
		return Submission{}, false
	}
	if c, ok := f.available(); !ok || c.err != "" {
		f.costs.forget(f.trial())
		return a.changeFailed(f.Change, "還沒讀到賣出日的成本，請稍後再試")
	}
	proceeds, _ := settledAmount(f.Proceeds)
	cost, _ := settledAmount(f.Cost)
	t := rules.Transfer{Date: f.Date.Peek(), Item: saleItem, FromAccountID: f.AccountID, ToAccountID: f.SettlementID, Amount: cost, ToAmount: proceeds}
	if f.Editing() {
		t.Item, t.Note, t.TagIDs = f.original.Item, f.original.Note, f.original.TagIDs
	}
	txID := f.txID
	if !f.Editing() {
		txID = NewID()
	}
	return a.sendChanges(f.Change, newOrEdit(txID, f.Editing(), t, now))
}
