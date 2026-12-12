package screen

import (
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type SaleTrial struct {
	AccountID, Date, TxID string
}

type SellForm struct {
	AccountID      string
	SettlementID   string
	SettlementName string
	Proceeds, Cost Calculator
	CostActive     bool
	Date           string
	Tried          bool
	Change         FormChange

	txID     string
	original rules.Transfer
	costs    map[SaleTrial]saleCost
	reading  map[SaleTrial]bool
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

func (f *SellForm) Editing() bool { return f.txID != "" }

func (f *SellForm) ChooseCost(on bool) { f.CostActive = on }

func (f *SellForm) Press(key CalcKey) {
	f.Tried = false
	if f.CostActive {
		f.Cost.Press(key)
		return
	}
	f.Proceeds.Press(key)
}

func (f *SellForm) Trial() SaleTrial { return f.trial() }

func (f *SellForm) trial() SaleTrial {
	return SaleTrial{AccountID: f.AccountID, Date: f.Date, TxID: f.txID}
}

func (f *SellForm) available() (saleCost, bool) {
	c, ok := f.costs[f.trial()]
	return c, ok
}

func (f *SellForm) CostError() string {
	c, _ := f.available()
	return c.err
}

func (f *SellForm) costProblem() (saleProblem, int64) {
	cost, ok := settledAmount(f.Cost)
	if !ok || f.Cost.blank() {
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
	case p == saleCostTooHigh && f.Tried:
		return "不能大於賣出日的成本 " + FormatAmount(limit, rules.HomeCurrency), true
	}
	c, ok := f.available()
	if !ok || c.err != "" {
		return "", false
	}
	return "賣出日的成本 " + FormatAmount(c.cost, rules.HomeCurrency), false
}

func (f *SellForm) ProceedsProblem() string {
	if proceeds, ok := settledAmount(f.Proceeds); ok && !f.Proceeds.blank() && proceeds < 0 {
		return "實收金額不能是負數"
	}
	return ""
}

func (f *SellForm) GainLoss() string {
	proceeds, okP := settledAmount(f.Proceeds)
	cost, okC := settledAmount(f.Cost)
	if !okP || !okC || f.Proceeds.blank() || f.Cost.blank() || f.ProceedsProblem() != "" {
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
	a.SellForm = a.sellFormOf(p, a.today)
}

func (a *App) sellFormOf(p rules.PaymentAccount, date string) *SellForm {
	f := &SellForm{AccountID: p.ID, SettlementID: p.SettlementAccountID, Date: date,
		Proceeds: Calculator{Currency: rules.HomeCurrency}, Cost: Calculator{Currency: rules.HomeCurrency}}
	if s, ok := a.paymentAccount(p.SettlementAccountID); ok {
		f.SettlementName = s.Name
	}
	return f
}

func (a *App) openRecordedSale(tx rules.TransactionRow, t rules.Transfer) {
	p, ok := a.paymentAccount(t.FromAccountID)
	if !ok {
		return
	}
	f := a.sellFormOf(p, t.Date)
	f.txID, f.CostActive, f.original = tx.ID, true, t
	f.Proceeds, f.Cost = showing(rules.HomeCurrency, t.ToAmount), showing(rules.HomeCurrency, t.Amount)
	a.SellForm = f
}

func (a *App) SellCostWanted() (SaleTrial, bool) {
	f := a.SellForm
	if f == nil {
		return SaleTrial{}, false
	}
	t := f.trial()
	if _, tried := f.costs[t]; tried || f.reading[t] {
		return t, false
	}
	if f.reading == nil {
		f.reading = map[SaleTrial]bool{}
	}
	f.reading[t] = true
	return t, true
}

func (a *App) SellCostRead(t SaleTrial, cost int64, err error) {
	f := a.SellForm
	if f == nil || f.AccountID != t.AccountID || f.txID != t.TxID {
		return
	}
	delete(f.reading, t)
	if f.costs == nil {
		f.costs = map[SaleTrial]saleCost{}
	}
	c := saleCost{cost: cost}
	if err != nil {
		c = saleCost{err: errorText(err)}
	}
	f.costs[t] = c
}

func (a *App) SellSave(now time.Time) (Submission, bool) {
	f := a.SellForm
	if f == nil {
		return Submission{}, false
	}
	if equalsWhereWaiting(&f.Proceeds, &f.Cost) {
		return Submission{}, false
	}
	if !f.CostActive && f.Cost.blank() && !f.Proceeds.blank() {
		f.CostActive = true
		return Submission{}, false
	}
	if f.Proceeds.blank() || f.Cost.blank() {
		return a.changeFailed(&f.Change, "請輸入實收和賣掉的成本")
	}
	f.Tried = true
	if p, _ := f.costProblem(); p != saleFine || f.ProceedsProblem() != "" {
		return Submission{}, false
	}
	if c, ok := f.available(); !ok || c.err != "" {
		return a.changeFailed(&f.Change, "還沒讀到賣出日的成本，請稍後再試")
	}
	proceeds, _ := settledAmount(f.Proceeds)
	cost, _ := settledAmount(f.Cost)
	t := rules.Transfer{Date: f.Date, Item: saleItem, FromAccountID: f.AccountID, ToAccountID: f.SettlementID, Amount: cost, ToAmount: proceeds}
	if f.Editing() {
		t.Item, t.Note, t.TagIDs = f.original.Item, f.original.Note, f.original.TagIDs
	}
	txID := f.txID
	if !f.Editing() {
		txID = NewID()
	}
	return a.sendChanges(&f.Change, newOrEdit(txID, f.Editing(), t, now))
}
