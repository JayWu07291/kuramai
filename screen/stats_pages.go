package screen

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type StatsPageKind int

const (
	StatsPageCategory StatsPageKind = iota
	StatsPageList
	StatsPageMerchants
)

type StatsPage struct {
	Kind                                  StatsPageKind
	CategoryID, SubcategoryID, MerchantID string
	Bucket                                string
}

func (a *App) StatsPages() []StatsPage { return a.StatsState.pages.Get() }

func (a *App) OpenStatsPage(p StatsPage) {
	a.StatsState.pages.Set(append(slices.Clone(a.StatsState.pages.Peek()), p))
}

func (a *App) CloseStatsPage() {
	st := a.StatsState.pages.Peek()
	if len(st) > 0 {
		a.StatsState.pages.Set(slices.Clone(st[:len(st)-1]))
	}
	a.forgetDrill()
}

func (a *App) CloseStatsPages() {
	a.StatsState.pages.Set(nil)
	a.forgetDrill()
}

func (a *App) forgetDrill() {
	if !slices.ContainsFunc(a.StatsState.pages.Peek(), func(p StatsPage) bool { return p.Kind == StatsPageList }) {
		a.StatsState.StatsDrill.Set(StatsDrillResults{})
	}
}

func (a *App) prevCategory(id string) (view.CategoryStat, bool) {
	prev, ok := a.lens().prevData()
	if !ok {
		return view.CategoryStat{}, false
	}
	for _, c := range prev.Categories {
		if c.CategoryID == id {
			return c, true
		}
	}
	return view.CategoryStat{}, true
}

func (a *App) statsCategory(id string) (view.StatsQuery, view.CategoryStat, bool) {
	q, r, ok := a.lens().now()
	if !ok {
		return q, view.CategoryStat{}, false
	}
	for _, c := range r.Data.Categories {
		if c.CategoryID == id {
			return q, c, true
		}
	}
	return q, view.CategoryStat{}, false
}

func (a *App) StatsCategoryPage(id string) StatsDetail {
	q, c, ok := a.statsCategory(id)
	if !ok {
		return StatsDetail{}
	}
	d := StatsDetail{Title: c.Name, Label: periodLabel(q) + "・" + StatsTabName(q.Tab), Big: statsMoney(c.Amount)}
	prev, prevOK := a.prevCategory(id)
	if prevOK {
		d.Small = compareText(a.prevName(q), c.Amount-prev.Amount)
	}
	before := map[string]int64{}
	for _, sub := range prev.Subcategories {
		before[sub.SubcategoryID] = sub.Amount
	}
	var positive int64
	for _, sub := range c.Subcategories {
		positive += max(0, sub.Amount)
	}
	for _, sub := range c.Subcategories {
		if sub.Amount > 0 {
			d.Parts = append(d.Parts, StatsPart{ID: sub.SubcategoryID, Name: sub.Name, Swatch: sub.Swatch, Share: float32(sub.Amount) / float32(positive)})
		}
		row := StatsRow{ID: sub.SubcategoryID, Name: sub.Name, Icon: sub.Icon, Swatch: sub.Swatch,
			Detail: fmt.Sprintf("%d 筆・%s", sub.Count, percentText(sub.Amount, positive)), Amount: statsMoney(sub.Amount)}
		row.Delta, row.DeltaLabel = delta(a.prevName(q), sub.Name, sub.Amount, before[sub.SubcategoryID], prevOK)
		d.Rows = append(d.Rows, row)
	}
	return d
}

func (a *App) drillFilter(p StatsPage) view.StatsDrillFilter {
	return view.StatsDrillFilter{Query: a.StatsQuery(), CategoryID: p.CategoryID, SubcategoryID: p.SubcategoryID, MerchantID: p.MerchantID, BalanceBucket: p.Bucket}
}

func (a *App) StatsDrillWanted() (view.StatsDrillFilter, bool) {
	st := a.StatsState.pages.Get()
	for _, p := range slices.Backward(st) {
		if p.Kind == StatsPageList {
			return a.drillFilter(p), true
		}
	}
	return view.StatsDrillFilter{}, false
}

func (a *App) drillStillWanted(filter view.StatsDrillFilter) bool {
	return ui.Untrack(func() bool {
		f, ok := a.StatsDrillWanted()
		return ok && f == filter
	})
}

func (a *App) SetStatsDrillDown(filter view.StatsDrillFilter, rows []view.TransactionView) {
	if a.drillStillWanted(filter) {
		a.StatsState.StatsDrill.Set(StatsDrillResults{Filter: filter, Rows: rows, Ready: true})
	}
}

func (a *App) StatsDrillFailed(filter view.StatsDrillFilter, err error) {
	if a.drillStillWanted(filter) {
		a.StatsState.StatsDrill.Set(StatsDrillResults{Filter: filter, Ready: true, Error: errorText(err)})
	}
}

type StatsList struct {
	StatsDetail
	Stage  StatsStage
	Error  string
	Groups []SearchGroup
}

func (a *App) StatsList(p StatsPage) StatsList {
	q := a.StatsQuery()
	var l StatsList
	switch {
	case p.Bucket != "":
		l.Title, l.Label = bucketLabel(p.Bucket), "結餘"
		if _, r, ok := a.lens().now(); ok {
			for _, b := range r.Data.BalanceLine {
				if b.Bucket == p.Bucket {
					l.Big, l.Small = statsMoney(b.Net), "收入 "+statsMoney(b.Income)+"・支出 "+statsMoney(b.Expense)
				}
			}
		}
	case p.MerchantID != "":
		l.Label = periodLabel(q) + "・店家"
		if _, r, ok := a.lens().now(); ok {
			prev, prevOK := a.lens().prevData()
			for _, m := range r.Data.Merchants {
				if m.MerchantID != p.MerchantID {
					continue
				}
				l.Title, l.Big, l.Small = m.Name, statsMoney(m.Amount), fmt.Sprintf("%d 筆", m.Count)
				if prevOK {
					var before int64
					for _, pm := range prev.Merchants {
						if pm.MerchantID == m.MerchantID {
							before = pm.Amount
						}
					}
					l.Small += "・" + compareText(a.prevName(q), m.Amount-before)
				}
			}
		}
	default:
		_, c, ok := a.statsCategory(p.CategoryID)
		if !ok {
			break
		}
		l.Label = periodLabel(q) + "・" + c.Name
		prev, prevOK := a.prevCategory(p.CategoryID)
		for _, sub := range c.Subcategories {
			if sub.SubcategoryID != p.SubcategoryID {
				continue
			}
			l.Title, l.Big, l.Small = sub.Name, statsMoney(sub.Amount), fmt.Sprintf("%d 筆", sub.Count)
			if prevOK {
				var before int64
				for _, ps := range prev.Subcategories {
					if ps.SubcategoryID == sub.SubcategoryID {
						before = ps.Amount
					}
				}
				l.Small += "・" + compareText(a.prevName(q), sub.Amount-before)
			}
		}
	}
	r := a.StatsState.StatsDrill.Get()
	switch {
	case !r.Ready || r.Filter != a.drillFilter(p):
		return l
	case r.Error != "":
		l.Stage, l.Error = StatsFailed, r.Error
		return l
	}
	l.Stage = StatsReady
	l.Groups, l.Error = drillGroups(p, r.Rows, a.settingsBase.Get())
	return l
}

func drillGroups(p StatsPage, rows []view.TransactionView, s rules.Settings) ([]SearchGroup, string) {
	n := namesOf(s)
	var groups []SearchGroup
	sums := map[string]int64{}
	for _, tv := range rows {
		t := tv.Row
		built, err := rowsOf(t, n)
		if err != nil {
			return nil, errorText(err)
		}
		row := built[0]
		if sub := subcategoryOf(t); t.Kind == rules.KindTransfer && sub != "" {
			row = built[len(built)-1]
			row.Title = n.subcategories[sub].Name
			row.Icon, row.Swatch = n.style(sub)
			row.Amount = bySymbol(n.net(t), rules.HomeCurrency)
			if t.PendingFill {
				row.Amount = Money{Text: Unknown}
			}
		}
		row.DeleteID = ""
		key := "amount"
		if p.Bucket != "" {
			key = t.Date
		} else {
			row.Detail = dayLabel(t.Date)
		}
		if g := len(groups); g == 0 || groups[g-1].Key != key {
			head := "金額由大到小"
			if p.Bucket != "" {
				head = dayLabel(t.Date)
			}
			groups = append(groups, SearchGroup{Key: key, Head: head})
		}
		g := &groups[len(groups)-1]
		g.Rows = append(g.Rows, row)
		sums[key] += n.net(t)
	}
	for i := range groups {
		g := &groups[i]
		if p.Bucket != "" {
			g.Total = statsMoney(sums[g.Key])
		} else {
			g.Total = strconv.Itoa(len(g.Rows)) + " 筆"
		}
	}
	return groups, ""
}

const (
	RangeStart = "start"
	RangeEnd   = "end"
)

type RangeDraft struct {
	Start, End, Focus, View *ui.Signal[string]
}

func (a *App) StatsRangeDraft() *RangeDraft { return a.StatsState.draft.Get() }

func (a *App) OpenStatsRange() {
	r := a.StatsState.span.Peek()
	a.StatsState.draft.Set(&RangeDraft{Start: ui.NewSignal(r.Start), End: ui.NewSignal(r.End), Focus: ui.NewSignal(RangeStart), View: ui.NewSignal(MonthOf(r.Start))})
}

func (a *App) CloseStatsRange() { a.StatsState.draft.Set(nil) }

func (a *App) RangeDayOff(date string) bool { return date > a.today.Get() }

func (a *App) FocusRange(which string) {
	d := a.StatsState.draft.Peek()
	if d == nil {
		return
	}
	d.Focus.Set(which)
	if which == RangeStart {
		d.View.Set(MonthOf(d.Start.Peek()))
	} else {
		d.View.Set(MonthOf(d.End.Peek()))
	}
}

func (a *App) PickRangeDay(date string) {
	d := a.StatsState.draft.Peek()
	if d == nil || date > a.today.Peek() {
		return
	}
	if d.Focus.Peek() == RangeStart {
		d.Start.Set(date)
		if date > d.End.Peek() {
			d.End.Set(date)
		}
		d.Focus.Set(RangeEnd)
		return
	}
	if date < d.Start.Peek() {
		d.Start.Set(date)
		return
	}
	d.End.Set(date)
}

func (a *App) firstMonth() string {
	if f := a.StatsState.first.Get(); f != "" {
		return MonthOf(f)
	}
	return ""
}

func (a *App) RangeViewStepper() StatsStepper {
	d := a.StatsState.draft.Get()
	if d == nil {
		return StatsStepper{}
	}
	v := d.View.Get()
	first := a.firstMonth()
	return StatsStepper{Label: MonthLabel(v), CanPrev: first == "" || v > first, CanNext: v < a.thisMonth.Get()}
}

func (a *App) StepRangeView(delta int) {
	d := a.StatsState.draft.Peek()
	if d == nil {
		return
	}
	v := ShiftMonth(d.View.Peek(), delta)
	if first := ui.Untrack(a.firstMonth); first != "" && v < first {
		v = first
	}
	d.View.Set(min(v, a.thisMonth.Peek()))
}

type RangeChip struct {
	Label      string
	Start, End string
	On         bool
}

func (a *App) RangeChips() []RangeChip {
	today := a.today.Get()
	y, _ := strconv.Atoi(today[:4])
	chips := []RangeChip{
		{Label: "今年", Start: today[:4] + "-01-01", End: today},
		{Label: "去年", Start: strconv.Itoa(y-1) + "-01-01", End: strconv.Itoa(y-1) + "-12-31"},
	}
	if first := a.StatsState.first.Get(); first != "" {
		chips = append(chips, RangeChip{Label: "全部期間", Start: first, End: today})
	}
	if d := a.StatsState.draft.Get(); d != nil {
		for i := range chips {
			chips[i].On = chips[i].Start == d.Start.Get() && chips[i].End == d.End.Get()
		}
	}
	return chips
}

func (a *App) ChooseRangeChip(c RangeChip) {
	d := a.StatsState.draft.Peek()
	if d == nil {
		return
	}
	d.Start.Set(c.Start)
	d.End.Set(c.End)
	d.View.Set(MonthOf(c.Start))
}

func (a *App) ApplyStatsRangeDraft() {
	d := a.StatsState.draft.Peek()
	if d == nil {
		return
	}
	a.ApplyStatsRange(d.Start.Peek(), d.End.Peek())
	a.StatsState.draft.Set(nil)
}
