package screen

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func newBudgetState(today string) BudgetState {
	return BudgetState{
		Budget:     ui.NewSignal[*view.BudgetStatus](nil),
		BudgetForm: ui.NewSignal[*BudgetForm](nil),
		open:       ui.NewSignal(false),
		month:      ui.NewSignal(MonthOf(today)),
		page:       ui.NewSignalFunc(budgetPage{}, nil),
	}
}

const budgetMonths = 12

type budgetPage struct {
	month  string
	status view.BudgetStatus
	spent  view.StatsData
	ready  bool
	err    string
}

func (a *App) OpenBudget() {
	a.BudgetState.month.Set(a.thisMonth.Peek())
	a.BudgetState.open.Set(true)
}

func (a *App) CloseBudget() {
	a.BudgetState.open.Set(false)
	a.BudgetState.BudgetForm.Set(nil)
}

func (a *App) BudgetOpen() bool { return a.BudgetState.open.Get() }

func (a *App) BudgetWanted() (string, bool) {
	return a.BudgetState.month.Get(), a.BudgetState.open.Get()
}

func (a *App) StepBudget(delta int) {
	m := ShiftMonth(a.BudgetState.month.Peek(), delta)
	this := a.thisMonth.Peek()
	m = max(min(m, this), ShiftMonth(this, 1-budgetMonths))
	a.BudgetState.month.Set(m)
}

func (a *App) BudgetStepper() StatsStepper {
	m := a.BudgetState.month.Get()
	this := a.thisMonth.Get()
	return StatsStepper{Label: MonthLabel(m), CanPrev: m > ShiftMonth(this, 1-budgetMonths), CanNext: m < this}
}

func (a *App) SetBudgetPage(month string, status view.BudgetStatus, spent view.StatsData) {
	a.BudgetState.page.Set(budgetPage{month: month, status: status, spent: spent, ready: true})
	a.SetThisMonthBudget(status)
}

func (a *App) BudgetPageFailed(month string, err error) {
	a.BudgetState.page.Set(budgetPage{month: month, ready: true, err: errorText(err)})
}

type BudgetRing struct {
	Label, Big, Small string
	Used              float32
	Over, Near        bool
}

type BudgetRow struct {
	ID, Name, Icon string
	Swatch         int
	Right, Note    string
	Used           float32
	Percent        int
	Over, Near     bool
}

type BudgetView struct {
	Stage  StatsStage
	Error  string
	Ring   BudgetRing
	Line   string
	Rows   []BudgetRow
	Others []StatsRow
}

func categoryLooks(s rules.Settings, kind rules.Kind) map[string]StatsRow {
	out := map[string]StatsRow{}
	for _, c := range s.Categories {
		if c.Kind == kind {
			out[c.ID] = StatsRow{ID: c.ID, Name: c.Name, Icon: c.Icon, Swatch: CategorySwatch(s.Categories, c.ID)}
		}
	}
	return out
}

func usedShare(spent, limit int64) float32 {
	if limit <= 0 {
		return 0
	}
	return min(1, max(0, float32(spent)/float32(limit)))
}

func daysLeft(month, today string) int {
	if MonthOf(today) != month {
		return 0
	}
	day, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return 0
	}
	end := time.Date(day.Year(), day.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	return int(end.Sub(day).Hours() / 24)
}

func (a *App) BudgetView() BudgetView {
	month := a.BudgetState.month.Get()
	p := a.BudgetState.page.Get()
	var v BudgetView
	switch {
	case !p.ready || p.month != month:
		return v
	case p.err != "":
		v.Stage, v.Error = StatsFailed, p.err
		return v
	case p.status.TotalLimit <= 0:
		v.Stage = StatsEmpty
		return v
	}
	b := p.status
	today := a.today.Get()
	v.Stage = StatsReady
	v.Ring = budgetRing(b, month, today)
	v.Line = "已用 " + statsMoney(b.TotalSpent) + "・預算 " + statsMoney(b.TotalLimit)
	if n := daysLeft(month, today); n > 0 {
		v.Line += "・還有 " + strconv.Itoa(n) + " 天"
	}
	looks := categoryLooks(a.settingsBase.Get(), rules.KindExpense)
	budgeted := map[string]bool{}
	for _, c := range b.ByCategory {
		if c.Limit <= 0 {
			continue
		}
		budgeted[c.CategoryID] = true
		look := looks[c.CategoryID]
		pc := percent(c.Spent, c.Limit)
		row := BudgetRow{ID: c.CategoryID, Name: c.Name, Icon: look.Icon, Swatch: look.Swatch, Percent: pc,
			Right: statsMoney(c.Spent) + " / " + statsMoney(c.Limit), Used: usedShare(c.Spent, c.Limit)}
		switch {
		case c.Spent > c.Limit:
			row.Over, row.Note = true, "超出 "+statsMoney(c.Spent-c.Limit)
		case c.Spent == c.Limit:
			row.Over, row.Note = true, "已用 100%"
		case c.Spent*100 >= c.Limit*rules.BudgetNearAlert:
			row.Near, row.Note = true, "已用 "+strconv.Itoa(pc)+"%，剩 "+statsMoney(c.Limit-c.Spent)
		default:
			row.Note = "剩 " + statsMoney(c.Limit-c.Spent)
		}
		v.Rows = append(v.Rows, row)
	}
	for _, c := range p.spent.Categories {
		if budgeted[c.CategoryID] || c.Amount <= 0 {
			continue
		}
		look := looks[c.CategoryID]
		v.Others = append(v.Others, StatsRow{ID: c.CategoryID, Name: c.Name, Icon: look.Icon, Swatch: c.Swatch, Amount: statsMoney(c.Amount)})
	}
	return v
}

func budgetRing(b view.BudgetStatus, month, today string) BudgetRing {
	r := BudgetRing{Label: "剩餘預算", Used: usedShare(b.TotalSpent, b.TotalLimit)}
	if b.Remaining < 0 {
		r.Label, r.Big, r.Small, r.Over = "超出預算", statsMoney(-b.Remaining), "預算 "+statsMoney(b.TotalLimit), true
		return r
	}
	r.Big = statsMoney(b.Remaining)
	if b.AlertLevel == rules.BudgetFullAlert {
		r.Over, r.Label, r.Small = true, "剩餘預算・已用 "+percentText(b.TotalSpent, b.TotalLimit), "預算 "+statsMoney(b.TotalLimit)
		return r
	}
	if b.AlertLevel == rules.BudgetNearAlert {
		r.Near, r.Label = true, "剩餘預算・已用 "+percentText(b.TotalSpent, b.TotalLimit)
	}
	switch {
	case month < MonthOf(today):
		r.Small = "這個月已結束"
	default:
		r.Small = "每日可用 " + statsMoney(wholeDollars(b.DailyAvailable))
	}
	return r
}

type BudgetFormRow struct {
	ID, Name, Icon string
	Swatch         int
	Amount         *Calculator
}

type BudgetForm struct {
	Total    *Calculator
	Rows     []BudgetFormRow
	Focus    *ui.Signal[string]
	Problem  *ui.Signal[string]
	Change   *ui.Signal[FormChange]
	Recorded bool
}

const BudgetTotalKey = "total"

func (a *App) OpenBudgetForm() {
	s := a.settingsBase.Peek()
	b := s.Budget
	f := &BudgetForm{
		Total:    newCalculator(rules.HomeCurrency),
		Focus:    ui.NewSignal(""),
		Problem:  ui.NewSignal(""),
		Change:   ui.NewSignal(FormChange{}),
		Recorded: b.Total > 0,
	}
	if b.Total > 0 {
		f.Total.setShowing(rules.HomeCurrency, b.Total, false)
	}
	looks := categoryLooks(s, rules.KindExpense)
	cats := slices.Clone(s.Categories)
	slices.SortStableFunc(cats, func(x, y rules.Category) int { return cmp.Compare(x.SortOrder, y.SortOrder) })
	for _, c := range cats {
		_, budgeted := b.ByCategory[c.ID]
		if c.Kind != rules.KindExpense || (c.Archived && !budgeted) {
			continue
		}
		row := BudgetFormRow{ID: c.ID, Name: c.Name, Icon: c.Icon, Swatch: looks[c.ID].Swatch, Amount: newCalculator(rules.HomeCurrency)}
		if amount := b.ByCategory[c.ID]; amount != 0 {
			row.Amount.setShowing(rules.HomeCurrency, amount, false)
		}
		f.Rows = append(f.Rows, row)
	}
	a.BudgetState.BudgetForm.Set(f)
}

func (a *App) CloseBudgetForm() { a.BudgetState.BudgetForm.Set(nil) }

func (f *BudgetForm) keys() []string {
	out := []string{BudgetTotalKey}
	for _, r := range f.Rows {
		out = append(out, r.ID)
	}
	return out
}

func (f *BudgetForm) Box(key string) *Calculator {
	if key == BudgetTotalKey {
		return f.Total
	}
	for _, r := range f.Rows {
		if r.ID == key {
			return r.Amount
		}
	}
	return nil
}

func (f *BudgetForm) Active() *Calculator { return f.Box(f.Focus.Get()) }

func (f *BudgetForm) FocusOn(key string) {
	if key == BudgetTotalKey {
		f.Problem.Set("")
	}
	f.Focus.Set(key)
}

func (f *BudgetForm) Press(key CalcKey) {
	if box := f.Box(f.Focus.Peek()); box != nil {
		box.Press(key)
	}
}

func (f *BudgetForm) Next() {
	keys := f.keys()
	i := slices.Index(keys, f.Focus.Peek())
	if i < 0 || i == len(keys)-1 {
		f.Focus.Set("")
		return
	}
	f.Focus.Set(keys[i+1])
}

func (f *BudgetForm) sum() int64 {
	var out int64
	for _, r := range f.Rows {
		out += r.Amount.amount()
	}
	return out
}

func (f *BudgetForm) SumText() string { return "合計 " + statsMoney(f.sum()) }

func (a *App) BudgetSave() (Submission, bool) {
	f := a.BudgetState.BudgetForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	boxes := []*Calculator{f.Total}
	for _, r := range f.Rows {
		boxes = append(boxes, r.Amount)
	}
	if equalsWhereWaiting(boxes...) {
		return Submission{}, false
	}
	total, _ := settledAmount(f.Total)
	b := rules.Budget{Total: total, ByCategory: map[string]int64{}}
	for _, r := range f.Rows {
		if amount, _ := settledAmount(r.Amount); amount != 0 {
			b.ByCategory[r.ID] = amount
		}
	}
	var sum int64
	for _, v := range b.ByCategory {
		sum += v
	}
	problem := ""
	switch {
	case total <= 0:
		problem = "輸入每月總預算"
	case sum > total:
		problem = "主類別的預算合計 " + statsMoney(sum) + "，比總預算多"
	default:
		if err := rules.ValidateBudget(b, a.settingsBase.Peek().Categories); err != nil {
			problem = errorText(err)
		}
	}
	if problem != "" {
		f.Problem.Set(problem)
		f.Focus.Set("")
		return Submission{}, false
	}
	return a.sendChanges(f.Change, rules.SaveBudget{Budget: b})
}

func (a *App) BudgetDelete() (Submission, bool) {
	f := a.BudgetState.BudgetForm.Peek()
	if f == nil {
		return Submission{}, false
	}
	return a.sendChanges(f.Change, rules.SaveBudget{Budget: rules.Budget{}})
}
