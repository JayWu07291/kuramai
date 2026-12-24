package screen

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

type ChartMode int

const (
	ChartRing ChartMode = iota
	ChartBars
	ChartLine
)

type StatsStage int

const (
	StatsLoading StatsStage = iota
	StatsFailed
	StatsEmpty
	StatsReady
)

type DateRange struct{ Start, End string }

var statsPeriods = []view.StatsPeriod{view.PeriodMonth, view.PeriodSixMonth, view.PeriodYear, view.PeriodCustom}

type statsState struct {
	tab       *ui.Signal[string]
	period    *ui.Signal[view.StatsPeriod]
	month     *ui.Signal[string]
	year      *ui.Signal[string]
	span      *ui.Signal[DateRange]
	charts    *ui.Signal[[4]ChartMode]
	ascending *ui.Signal[bool]
	pick      *ui.Signal[string]
	results   *ui.Signal[map[view.StatsQuery]StatsResults]
	first     *ui.Signal[string]
	known     *ui.Signal[bool]
	budget    *ui.Signal[*view.BudgetStatus]
	budgetErr *ui.Signal[string]
	pages     *ui.Signal[[]StatsPage]
	draft     *ui.Signal[*RangeDraft]
}

func newStatsState(today string) statsState {
	return statsState{
		tab:       ui.NewSignal(view.TabExpense),
		period:    ui.NewSignal(view.PeriodMonth),
		month:     ui.NewSignal(MonthOf(today)),
		year:      ui.NewSignal(today[:4]),
		span:      ui.NewSignal(DateRange{Start: MonthOf(today) + "-01", End: today}),
		charts:    ui.NewSignal([4]ChartMode{ChartRing, ChartBars, ChartBars, ChartBars}),
		ascending: ui.NewSignal(false),
		pick:      ui.NewSignal(""),
		results:   ui.NewSignalFunc(map[view.StatsQuery]StatsResults(nil), nil),
		first:     ui.NewSignal(""),
		known:     ui.NewSignal(false),
		budget:    ui.NewSignal[*view.BudgetStatus](nil),
		budgetErr: ui.NewSignal(""),
		pages:     ui.NewSignalFunc([]StatsPage(nil), slices.Equal[[]StatsPage]),
		draft:     ui.NewSignal[*RangeDraft](nil),
	}
}

type StatsLens struct {
	a      *App
	tab    string
	period view.StatsPeriod
}

func (a *App) StatsAt(tab string, period view.StatsPeriod) StatsLens {
	return StatsLens{a: a, tab: tab, period: period}
}

func (a *App) lens() StatsLens { return a.StatsAt(a.StatsState.tab.Get(), a.StatsState.period.Get()) }

func (a *App) StatsNow() StatsLens { return a.lens() }

func (l StatsLens) Tab() string { return l.tab }

func (l StatsLens) Period() view.StatsPeriod { return l.period }

func (l StatsLens) Label() string { return periodLabel(l.Query()) }

func (a *App) StatsQuery() view.StatsQuery { return a.lens().Query() }

func (a *App) StatsPrevQuery() (view.StatsQuery, bool) { return a.lens().PrevQuery() }

func (a *App) StatsTab() string { return a.StatsState.tab.Get() }

func (a *App) StatsPeriod() view.StatsPeriod { return a.StatsState.period.Get() }

func (l StatsLens) Query() view.StatsQuery {
	a := l.a
	q := view.StatsQuery{Tab: l.tab, Period: l.period}
	switch q.Period {
	case view.PeriodMonth, view.PeriodSixMonth:
		q.Anchor = a.StatsState.month.Get()
	case view.PeriodYear:
		q.Anchor = a.StatsState.year.Get()
	case view.PeriodCustom:
		r := a.StatsState.span.Get()
		q.StartDate, q.EndDate = r.Start, r.End
	}
	return q
}

func (l StatsLens) PrevQuery() (view.StatsQuery, bool) {
	a := l.a
	q := l.Query()
	if !a.hasHistory(q) {
		return view.StatsQuery{}, false
	}
	switch q.Period {
	case view.PeriodMonth:
		q.Anchor = ShiftMonth(q.Anchor, -1)
	case view.PeriodSixMonth:
		q.Anchor = ShiftMonth(q.Anchor, -6)
	case view.PeriodYear:
		if q.Anchor == a.today.Get()[:4] {
			return view.StatsQuery{Tab: q.Tab, Period: view.PeriodCustom, StartDate: shiftYear(q.Anchor, -1) + "-01-01", EndDate: sameDayLastYear(a.today.Get())}, true
		}
		q.Anchor = shiftYear(q.Anchor, -1)
	default:
		return view.StatsQuery{}, false
	}
	return q, true
}

func sameDayLastYear(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	last := time.Date(d.Year()-1, d.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, -1)
	return time.Date(d.Year()-1, d.Month(), min(d.Day(), last.Day()), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

func prevStart(q view.StatsQuery) string {
	switch q.Period {
	case view.PeriodMonth:
		return ShiftMonth(q.Anchor, -1)
	case view.PeriodSixMonth:
		return ShiftMonth(q.Anchor, -11)
	case view.PeriodYear:
		return shiftYear(q.Anchor, -1) + "-01"
	}
	return ""
}

func (a *App) hasHistory(q view.StatsQuery) bool {
	if q.Period == view.PeriodCustom {
		return false
	}
	if !a.StatsState.known.Get() {
		return true
	}
	first := a.StatsState.first.Get()
	return first != "" && prevStart(q) >= MonthOf(first)
}

func shiftYear(year string, delta int) string {
	y, err := strconv.Atoi(year)
	if err != nil {
		return year
	}
	return strconv.Itoa(y + delta)
}

func (a *App) ChooseStatsTab(tab string) {
	if tab == a.StatsState.tab.Peek() {
		return
	}
	a.StatsState.tab.Set(tab)
	a.StatsState.pick.Set("")
}

func (a *App) ChooseStatsPeriod(p view.StatsPeriod) {
	if p == a.StatsState.period.Peek() {
		return
	}
	if p == view.PeriodSixMonth {
		if first := ui.Untrack(a.firstMonth); first != "" {
			a.StatsState.month.Set(min(max(a.StatsState.month.Peek(), ShiftMonth(first, 5)), a.thisMonth.Peek()))
		}
	}
	a.StatsState.period.Set(p)
	a.StatsState.pick.Set("")
}

func (a *App) ApplyStatsRange(start, end string) {
	if end < start {
		start, end = end, start
	}
	a.StatsState.span.Set(DateRange{Start: start, End: end})
	a.ChooseStatsPeriod(view.PeriodCustom)
	a.StatsState.pick.Set("")
}

func (a *App) StatsRange() DateRange { return a.StatsState.span.Get() }

func (a *App) StepStats(delta int) {
	if delta < 0 && !ui.Untrack(a.StatsStepper).CanPrev {
		return
	}
	switch a.StatsState.period.Peek() {
	case view.PeriodMonth, view.PeriodSixMonth:
		m := min(ShiftMonth(a.StatsState.month.Peek(), delta), a.thisMonth.Peek())
		if first := ui.Untrack(a.firstMonth); first != "" && a.StatsState.period.Peek() == view.PeriodMonth {
			m = max(m, first)
		}
		a.StatsState.month.Set(m)
	case view.PeriodYear:
		y := shiftYear(a.StatsState.year.Peek(), delta)
		a.StatsState.year.Set(min(y, a.today.Peek()[:4]))
	default:
		return
	}
	a.StatsState.pick.Set("")
}

func (a *App) canStepBack(q view.StatsQuery) bool {
	if !a.StatsState.known.Get() {
		return true
	}
	first := a.StatsState.first.Get()
	if first == "" {
		return false
	}
	switch q.Period {
	case view.PeriodMonth:
		return q.Anchor > MonthOf(first)
	case view.PeriodSixMonth:
		return ShiftMonth(q.Anchor, -5) > MonthOf(first)
	case view.PeriodYear:
		return q.Anchor > first[:4]
	}
	return false
}

type StatsStepper struct {
	Label            string
	Custom           bool
	CanPrev, CanNext bool
}

func (a *App) StatsStepper() StatsStepper {
	q := a.StatsQuery()
	st := StatsStepper{Label: periodLabel(q), CanPrev: a.canStepBack(q)}
	switch q.Period {
	case view.PeriodMonth, view.PeriodSixMonth:
		st.CanNext = q.Anchor < a.thisMonth.Get()
	case view.PeriodYear:
		st.CanNext = q.Anchor < a.today.Get()[:4]
	default:
		st.Custom, st.CanPrev = true, false
	}
	return st
}

func periodLabel(q view.StatsQuery) string {
	switch q.Period {
	case view.PeriodMonth:
		return MonthLabel(q.Anchor)
	case view.PeriodSixMonth:
		start := ShiftMonth(q.Anchor, -5)
		if start[:4] == q.Anchor[:4] {
			return MonthLabel(start) + " – " + monthNumber(q.Anchor) + " 月"
		}
		return MonthLabel(start) + " – " + MonthLabel(q.Anchor)
	case view.PeriodYear:
		return q.Anchor + " 年"
	}
	return SlashDate(q.StartDate) + " – " + SlashDate(q.EndDate)
}

func monthNumber(month string) string {
	n, _ := strconv.Atoi(month[5:7])
	return strconv.Itoa(n)
}

func SlashDate(date string) string {
	if len(date) != len(time.DateOnly) {
		return date
	}
	return date[:4] + "/" + date[5:7] + "/" + date[8:]
}

func prevName(q view.StatsQuery) string {
	switch q.Period {
	case view.PeriodMonth:
		if q.Anchor[5:7] == "01" {
			return "去年 12 月"
		}
		return monthNumber(ShiftMonth(q.Anchor, -1)) + " 月"
	case view.PeriodSixMonth:
		return "前 6 個月"
	case view.PeriodYear:
		return shiftYear(q.Anchor, -1) + " 年"
	}
	return ""
}

func (a *App) prevName(q view.StatsQuery) string {
	name := prevName(q)
	if q.Period == view.PeriodYear && q.Anchor == a.today.Get()[:4] {
		name += "同期"
	}
	return name
}

func spaced(prefix, name string) string {
	if name != "" && name[0] >= '0' && name[0] <= '9' {
		return prefix + " " + name
	}
	return prefix + name
}

func compareText(name string, diff int64) string {
	if name == "" {
		return ""
	}
	switch {
	case diff > 0:
		return spaced("比", name) + "多 " + statsMoney(diff)
	case diff < 0:
		return spaced("比", name) + "少 " + statsMoney(-diff)
	}
	return spaced("和", name) + "相同"
}

func deltaText(diff int64) string {
	switch {
	case diff > 0:
		return "↑ " + statsMoney(diff)
	case diff < 0:
		return "↓ " + statsMoney(-diff)
	}
	return "持平"
}

func statsMoney(amount int64) string { return FormatAmount(amount, rules.HomeCurrency) }

func percent(part, total int64) int {
	if total <= 0 {
		return 0
	}
	return int(math.Round(float64(part) * 100 / float64(total)))
}

func percentText(part, total int64) string { return strconv.Itoa(percent(part, total)) + "%" }

func StatsTabName(tab string) string {
	switch tab {
	case view.TabIncome:
		return "收入"
	case view.TabBalance:
		return "結餘"
	}
	return "支出"
}

const statsKept = 24

func (a *App) keepStats(r StatsResults) {
	cache := maps.Clone(a.StatsState.results.Peek())
	if cache == nil {
		cache = map[view.StatsQuery]StatsResults{}
	}
	cache[r.Query] = r
	a.StatsState.order = append(slices.DeleteFunc(a.StatsState.order, func(q view.StatsQuery) bool { return q == r.Query }), r.Query)
	shown := ui.Untrack(a.StatsQuery)
	prev := ui.Untrack(func() view.StatsQuery { p, _ := a.StatsPrevQuery(); return p })
	for i := 0; len(a.StatsState.order) > statsKept && i < len(a.StatsState.order); {
		q := a.StatsState.order[i]
		if q == shown || q == prev {
			i++
			continue
		}
		delete(cache, q)
		a.StatsState.order = slices.Delete(a.StatsState.order, i, i+1)
	}
	a.StatsState.results.Set(cache)
	if r.Query == shown {
		a.StatsState.Stats.Set(r)
	}
}

func (a *App) StatsLedgerVersion(v int64) {
	if v == a.StatsState.version {
		return
	}
	a.StatsState.version = v
	a.StatsState.order = nil
	a.StatsState.results.Set(nil)
}

func (a *App) SetStats(q view.StatsQuery, data view.StatsData) {
	a.keepStats(StatsResults{Query: q, Data: data, Ready: true})
}

func (a *App) StatsFailed(q view.StatsQuery, err error) {
	a.keepStats(StatsResults{Query: q, Ready: true, Error: errorText(err)})
}

func (a *App) SetFirstTransactionDate(date string) {
	a.StatsState.first.Set(date)
	a.StatsState.known.Set(true)
}

func (a *App) FirstTransactionDate() string { return a.StatsState.first.Get() }

func (a *App) SetThisMonthBudget(status view.BudgetStatus) {
	if status.Month == a.thisMonth.Peek() {
		a.StatsState.budget.Set(&status)
		a.StatsState.budgetErr.Set("")
	}
}

func (a *App) ThisMonthBudgetFailed(err error) { a.StatsState.budgetErr.Set(errorText(err)) }

func (a *App) StatsLive() bool {
	r := a.StatsState.Stats.Get()
	return r.Ready && r.Error == "" && (!a.StatsState.known.Get() || a.StatsState.first.Get() != "")
}

func (l StatsLens) now() (view.StatsQuery, StatsResults, bool) {
	q := l.Query()
	r := l.a.StatsState.results.Get()[q]
	return q, r, r.Ready && r.Error == ""
}

func (l StatsLens) prevData() (view.StatsData, bool) {
	p, ok := l.PrevQuery()
	if !ok {
		return view.StatsData{}, false
	}
	r := l.a.StatsState.results.Get()[p]
	return r.Data, r.Ready && r.Error == ""
}

type StatsSummary struct {
	Stage                 StatsStage
	NoLedger              bool
	Label, Total, Compare string
	EmptyTitle, EmptyText string
	Error                 string
}

func statsEmpty(q view.StatsQuery, d view.StatsData) bool {
	if q.Tab == view.TabBalance {
		return !slices.ContainsFunc(d.BalanceLine, func(p view.BalancePoint) bool { return p.Income != 0 || p.Expense != 0 })
	}
	return d.Total == 0 && len(d.Categories) == 0
}

func (l StatsLens) Summary() StatsSummary {
	a := l.a
	q := l.Query()
	r := a.StatsState.results.Get()[q]
	name := StatsTabName(q.Tab)
	s := StatsSummary{Label: "總" + name}
	if q.Tab == view.TabBalance {
		s.Label = name
	}
	switch {
	case !r.Ready:
		return s
	case r.Error != "":
		s.Stage, s.Error = StatsFailed, r.Error
		return s
	case statsEmpty(q, r.Data) && a.StatsState.known.Get() && a.StatsState.first.Get() == "":
		s.Stage, s.NoLedger = StatsEmpty, true
		s.EmptyTitle, s.EmptyText = "還沒有可以統計的交易", "記下第 1 筆支出或收入後，這裡會依類別統計。"
		return s
	case statsEmpty(q, r.Data):
		s.Stage = StatsEmpty
		s.EmptyTitle = "這段期間沒有" + name
		if q.Period == view.PeriodMonth {
			s.EmptyTitle = "這個月沒有" + name
		}
		if q.Tab == view.TabIncome {
			s.EmptyText = "收入記下後會出現在這裡。"
		}
		return s
	}
	s.Stage, s.Total = StatsReady, statsMoney(r.Data.Total)
	if prev, ok := l.prevData(); ok {
		s.Compare = compareText(a.prevName(q), r.Data.Total-prev.Total)
	}
	return s
}

func (l StatsLens) Chart() ChartMode {
	a := l.a
	if l.tab == view.TabBalance {
		return ChartLine
	}
	return a.StatsState.charts.Get()[slices.Index(statsPeriods, l.period)]
}

func (a *App) ToggleStatsChart() {
	i := slices.Index(statsPeriods, a.StatsState.period.Peek())
	charts := a.StatsState.charts.Peek()
	charts[i] = ChartBars - charts[i]
	a.StatsState.charts.Set(charts)
	a.StatsState.pick.Set("")
}

func (a *App) ToggleStatsSort() { a.StatsState.ascending.Set(!a.StatsState.ascending.Peek()) }

func (a *App) StatsAscending() bool { return a.StatsState.ascending.Get() }

func (a *App) PickStatsCategory(id string) {
	if a.StatsState.pick.Peek() == id {
		id = ""
	}
	a.StatsState.pick.Set(id)
}

func (a *App) StatsPicked() string { return a.StatsState.pick.Get() }

type StatsPart struct {
	ID, Name string
	Swatch   int
	Share    float32
}

type StatsSlice struct {
	ID, Name string
	Swatch   int
	Amount   int64
	Share    float32
	Percent  string
	Parts    []StatsPart
}

func (l StatsLens) Slices() []StatsSlice {
	_, r, ok := l.now()
	if !ok {
		return nil
	}
	positive := positiveTotal(r.Data)
	var out []StatsSlice
	for _, c := range r.Data.Categories {
		if c.Amount <= 0 {
			continue
		}
		sl := StatsSlice{ID: c.CategoryID, Name: c.Name, Swatch: c.Swatch, Amount: c.Amount, Share: float32(c.Amount) / float32(positive), Percent: percentText(c.Amount, positive)}
		var spent int64
		for _, sub := range c.Subcategories {
			spent += max(0, sub.Amount)
		}
		for _, sub := range c.Subcategories {
			if sub.Amount > 0 {
				sl.Parts = append(sl.Parts, StatsPart{ID: sub.SubcategoryID, Name: sub.Name, Swatch: sub.Swatch, Share: sl.Share * float32(sub.Amount) / float32(spent)})
			}
		}
		out = append(out, sl)
	}
	return out
}

func positiveTotal(d view.StatsData) int64 {
	var out int64
	for _, c := range d.Categories {
		out += max(0, c.Amount)
	}
	return out
}

type StatsCenter struct{ Name, Amount, Note string }

func (l StatsLens) Center() StatsCenter {
	a := l.a
	q, r, ok := l.now()
	if !ok {
		return StatsCenter{}
	}
	pick := a.StatsState.pick.Get()
	for _, sl := range l.Slices() {
		if sl.ID == pick {
			return StatsCenter{Name: sl.Name, Amount: statsMoney(sl.Amount), Note: sl.Percent}
		}
	}
	c := StatsCenter{Name: "總" + StatsTabName(q.Tab), Amount: statsMoney(r.Data.Total)}
	if prev, ok := l.prevData(); ok {
		c.Note = compareText(a.prevName(q), r.Data.Total-prev.Total)
	}
	return c
}

type StatsCallout struct{ ID, Name, Value string }

func (l StatsLens) focus() (StatsSlice, bool) {
	a := l.a
	all := l.Slices()
	if len(all) == 0 {
		return StatsSlice{}, false
	}
	pick := a.StatsState.pick.Get()
	for _, sl := range all {
		if sl.ID == pick {
			return sl, true
		}
	}
	return all[0], true
}

func (l StatsLens) Callout() StatsCallout {
	sl, ok := l.focus()
	if !ok {
		return StatsCallout{}
	}
	return StatsCallout{ID: sl.ID, Name: sl.Name, Value: sl.Percent + "・" + statsMoney(sl.Amount)}
}

type StatsLegendItem struct {
	ID, SubcategoryID string
	Name, Percent     string
	Swatch            int
	Picked, Dim       bool
}

func (l StatsLens) Legend() []StatsLegendItem {
	a := l.a
	if _, _, ok := l.now(); !ok {
		return nil
	}
	var out []StatsLegendItem
	if l.Chart() == ChartBars {
		focus, ok := l.focus()
		if !ok {
			return nil
		}
		for _, p := range focus.Parts {
			out = append(out, StatsLegendItem{ID: focus.ID, SubcategoryID: p.ID, Name: p.Name, Swatch: p.Swatch, Percent: strconv.Itoa(int(math.Round(float64(p.Share)*100))) + "%"})
		}
		return out
	}
	pick := a.StatsState.pick.Get()
	for _, sl := range l.Slices() {
		out = append(out, StatsLegendItem{ID: sl.ID, Name: sl.Name, Swatch: sl.Swatch, Percent: sl.Percent, Picked: sl.ID == pick, Dim: pick != "" && sl.ID != pick})
	}
	return out
}

type StatsRow struct {
	ID, Name, Icon    string
	Swatch            int
	Detail, Amount    string
	Delta, DeltaLabel string
	Tone              Tone
}

func (a *App) categoryIcons() map[string]string {
	out := map[string]string{}
	for _, c := range a.settingsBase.Get().Categories {
		out[c.ID] = c.Icon
	}
	return out
}

func delta(prev, name string, amount, before int64, prevOK bool) (string, string) {
	if !prevOK {
		return "", ""
	}
	diff := amount - before
	if diff == 0 {
		return "持平", name + spaced("和", prev) + "相同"
	}
	return deltaText(diff), name + compareText(prev, diff)
}

func (l StatsLens) Rows() []StatsRow {
	a := l.a
	q, r, ok := l.now()
	if !ok || q.Tab == view.TabBalance {
		return nil
	}
	prev, prevOK := l.prevData()
	before := map[string]int64{}
	for _, c := range prev.Categories {
		before[c.CategoryID] = c.Amount
	}
	icons := a.categoryIcons()
	var out []StatsRow
	positive := positiveTotal(r.Data)
	for _, c := range r.Data.Categories {
		row := StatsRow{ID: c.CategoryID, Name: c.Name, Icon: icons[c.CategoryID], Swatch: c.Swatch,
			Detail: fmt.Sprintf("%d 筆・%s", c.Count, percentText(c.Amount, positive)), Amount: statsMoney(c.Amount)}
		row.Delta, row.DeltaLabel = delta(a.prevName(q), c.Name, c.Amount, before[c.CategoryID], prevOK)
		out = append(out, row)
	}
	amounts := map[string]int64{}
	for _, c := range r.Data.Categories {
		amounts[c.CategoryID] = c.Amount
	}
	asc := a.StatsState.ascending.Get()
	slices.SortStableFunc(out, func(x, y StatsRow) int {
		if asc {
			return cmp.Compare(amounts[x.ID], amounts[y.ID])
		}
		return cmp.Compare(amounts[y.ID], amounts[x.ID])
	})
	return out
}

func (l StatsLens) merchantRows(q view.StatsQuery, list []view.MerchantStat) []StatsRow {
	a := l.a
	prev, prevOK := l.prevData()
	before := map[string]int64{}
	for _, m := range prev.Merchants {
		before[m.MerchantID] = m.Amount
	}
	out := make([]StatsRow, 0, len(list))
	for _, m := range list {
		row := StatsRow{ID: m.MerchantID, Name: m.Name, Detail: fmt.Sprintf("%d 筆", m.Count), Amount: statsMoney(m.Amount)}
		row.Delta, row.DeltaLabel = delta(a.prevName(q), m.Name, m.Amount, before[m.MerchantID], prevOK)
		out = append(out, row)
	}
	return out
}

const topMerchants = 5

func (l StatsLens) Merchants() ([]StatsRow, string) {
	q, r, ok := l.now()
	if !ok || q.Tab != view.TabExpense || len(r.Data.Merchants) == 0 {
		return nil, ""
	}
	all := r.Data.Merchants
	return l.merchantRows(q, all[:min(len(all), topMerchants)]), fmt.Sprintf("%d 家", len(all))
}

type StatsDetail struct {
	Title, Label, Big, Small string
	Parts                    []StatsPart
	Rows                     []StatsRow
}

func (l StatsLens) AllMerchants() StatsDetail {
	q, r, ok := l.now()
	if !ok {
		return StatsDetail{Title: "店家"}
	}
	var sum int64
	for _, m := range r.Data.Merchants {
		sum += m.Amount
	}
	return StatsDetail{
		Title: "店家",
		Label: fmt.Sprintf("%s・%s・%d 家", periodLabel(q), StatsTabName(q.Tab), len(r.Data.Merchants)),
		Big:   statsMoney(sum), Small: "有填店家的支出",
		Rows: l.merchantRows(q, r.Data.Merchants),
	}
}

type LinePoint struct {
	Bucket               string
	Income, Expense, Net int64
}

type StatsLine struct {
	Points []LinePoint
	Daily  bool
}

func (l StatsLens) Line() StatsLine {
	a := l.a
	_, r, ok := l.now()
	if !ok {
		return StatsLine{}
	}
	var out StatsLine
	today := a.today.Get()
	for _, p := range r.Data.BalanceLine {
		if p.Bucket > today[:len(p.Bucket)] {
			break
		}
		out.Points = append(out.Points, LinePoint{Bucket: p.Bucket, Income: p.Income, Expense: p.Expense, Net: p.Net})
	}
	out.Daily = len(out.Points) > 0 && len(out.Points[0].Bucket) == len(time.DateOnly)
	return out
}

func bucketLabel(bucket string) string {
	if len(bucket) == len(time.DateOnly) {
		return dayLabel(bucket)
	}
	return MonthLabel(bucket)
}

func (l StatsLens) BalanceRows() []StatsRow {
	q, r, ok := l.now()
	if !ok || q.Tab != view.TabBalance {
		return nil
	}
	var out []StatsRow
	for _, p := range slices.Backward(r.Data.BalanceLine) {
		if p.Income == 0 && p.Expense == 0 {
			continue
		}
		out = append(out, StatsRow{ID: p.Bucket, Name: bucketLabel(p.Bucket), Detail: "收入 " + statsMoney(p.Income) + "・支出 " + statsMoney(p.Expense),
			Amount: statsMoney(p.Net), Tone: withTone(Money{}, p.Net).Tone})
	}
	return out
}

func (l StatsLens) BalanceTitle() string {
	if l.Line().Daily {
		return "每天的結餘"
	}
	return "每月的結餘"
}

type StatsBudgetRow struct {
	Detail, Percent string
	Danger          bool
}

func (l StatsLens) BudgetRow() (StatsBudgetRow, bool) {
	a := l.a
	q, r, ok := l.now()
	if !ok || q.Tab != view.TabExpense || q.Period != view.PeriodMonth || q.Anchor != a.thisMonth.Get() || statsEmpty(q, r.Data) {
		return StatsBudgetRow{}, false
	}
	if a.StatsState.budgetErr.Get() != "" {
		return StatsBudgetRow{Detail: "讀不到預算"}, true
	}
	b := a.StatsState.budget.Get()
	if b == nil || b.TotalLimit <= 0 {
		return StatsBudgetRow{Detail: "還沒有預算"}, true
	}
	row := StatsBudgetRow{Percent: percentText(b.TotalSpent, b.TotalLimit)}
	switch {
	case b.Remaining < 0:
		row.Detail, row.Danger = "超出 "+statsMoney(-b.Remaining), true
		return row, true
	case b.Remaining == 0:
		row.Detail, row.Danger = "預算用完了", true
		return row, true
	}
	row.Detail = "剩 " + statsMoney(b.Remaining) + "・每日可用 " + statsMoney(wholeDollars(b.DailyAvailable))
	return row, true
}
