package screen

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/ui"
)

func newRecurringState() RecurringState {
	return RecurringState{
		Recurring:     ui.NewSignalFunc([]rules.RecurringRule(nil), nil),
		RecurringForm: ui.NewSignal[*RecurringForm](nil),
		open:          ui.NewSignal(false),
	}
}

const (
	scheduleMonths  = 12
	defaultEndCount = 12
	scheduleYears   = 3
	nextLookYears   = 100
)

type RecurringRow struct {
	ID, Title, Detail, Icon string
	Swatch                  int
	Transfer, Stopped       bool
	Amount                  string
}

type RecurringGroup struct {
	Label string
	Rows  []RecurringRow
}

func (a *App) OpenRecurring() { a.RecurringState.open.Set(true) }

func (a *App) CloseRecurring() {
	a.RecurringState.open.Set(false)
	a.RecurringState.RecurringForm.Set(nil)
}

func (a *App) RecurringOpen() bool { return a.RecurringState.open.Get() }

func (a *App) RecurringGroups() []RecurringGroup {
	s := a.settingsBase.Get()
	tomorrow := ShiftDay(a.today.Get(), 1)
	n := namesOf(s)
	type running struct {
		row  RecurringRow
		next string
	}
	var active []running
	var stopped []RecurringRow
	for _, r := range s.RecurringRules {
		next := nextScheduled(r, tomorrow)
		row := RecurringRow{ID: r.ID, Title: ruleTitle(s, r), Transfer: r.Kind == rules.KindTransfer, Stopped: r.Stopped, Amount: ruleAmount(r)}
		if !row.Transfer {
			row.Icon, row.Swatch = n.style(r.SubcategoryID)
		}
		parts := []string{EveryText(r)}
		if r.Stopped {
			row.Detail = strings.Join(append([]string{"已停止"}, parts...), "・")
			stopped = append(stopped, row)
			continue
		}
		if next == "" {
			parts = append(parts, "已結束")
		} else {
			parts = append(parts, "下一筆 "+shortDate(next, a.today.Get()))
		}
		if end := endText(r); end != "" {
			parts = append(parts, end)
		}
		row.Detail = strings.Join(parts, "・")
		active = append(active, running{row: row, next: next})
	}
	slices.SortStableFunc(active, func(x, y running) int {
		if (x.next == "") != (y.next == "") {
			if x.next == "" {
				return 1
			}
			return -1
		}
		return cmp.Compare(x.next, y.next)
	})
	var out []RecurringGroup
	if len(active) > 0 {
		g := RecurringGroup{Label: "進行中"}
		for _, r := range active {
			g.Rows = append(g.Rows, r.row)
		}
		out = append(out, g)
	}
	if len(stopped) > 0 {
		out = append(out, RecurringGroup{Label: "已停止", Rows: stopped})
	}
	return out
}

func nextScheduled(r rules.RecurringRule, from string) string {
	if d := rules.PreviewScheduledDates(r, from, 1, nextLookYears); len(d) > 0 {
		return d[0]
	}
	return ""
}

func ruleTitle(s rules.Settings, r rules.RecurringRule) string {
	if r.Item != "" {
		return r.Item
	}
	if r.Kind == rules.KindTransfer {
		return "轉帳"
	}
	for _, sub := range s.Subcategories {
		if sub.ID == r.SubcategoryID {
			return sub.Name
		}
	}
	return r.SubcategoryID
}

func ruleAmount(r rules.RecurringRule) string {
	if r.Kind == rules.KindExpense {
		return FormatAmount(-r.Amount, r.Currency)
	}
	return FormatAmount(r.Amount, r.Currency)
}

func EveryText(r rules.RecurringRule) string {
	every := func(unit string) string {
		if r.Interval > 1 {
			return "每 " + strconv.Itoa(r.Interval) + " " + unit + "的"
		}
		return ""
	}
	switch r.Freq {
	case rules.FreqWeekly:
		days := sortedUnique(r.Weekdays)
		var names []string
		for _, d := range days {
			names = append(names, weekdays[d%7])
		}
		list := strings.Join(names, "、")
		if len(days) == 7 {
			list = "每天"
		}
		if r.Interval > 1 {
			return every("週") + list
		}
		return "每週" + list
	case rules.FreqMonthly:
		var days []string
		for _, d := range sortedUnique(r.MonthDays) {
			days = append(days, strconv.Itoa(d))
		}
		head := "每月 "
		if r.Interval > 1 {
			head = every("個月") + " "
		}
		return head + strings.Join(days, "、") + " 日"
	}
	head := "每年 "
	if r.Interval > 1 {
		head = every("年") + " "
	}
	return head + strconv.Itoa(r.YearMonth) + "/" + strconv.Itoa(r.YearDay)
}

func endText(r rules.RecurringRule) string {
	switch r.EndKind {
	case rules.EndUntil:
		return "到 " + slashDate(r.EndDate)
	case rules.EndCount:
		return "剩 " + strconv.Itoa(max(0, r.EndCount-r.GeneratedCount)) + " 次"
	}
	return ""
}

func sortedUnique(values []int) []int {
	out := slices.Clone(values)
	slices.Sort(out)
	return slices.Compact(out)
}

func slashDate(date string) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return strconv.Itoa(t.Year()) + "/" + strconv.Itoa(int(t.Month())) + "/" + strconv.Itoa(t.Day())
}

func shortDate(date, today string) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	md := strconv.Itoa(int(t.Month())) + "/" + strconv.Itoa(t.Day())
	if date[:4] != today[:4] {
		return strconv.Itoa(t.Year()) + "/" + md
	}
	return md
}

type RecurringForm struct {
	ID          string
	Kind        *ui.Signal[rules.Kind]
	Subcategory *ui.Signal[string]
	Account     *ui.Signal[string]
	ToAccount   *ui.Signal[string]
	Merchant    *ui.Signal[string]
	Item        *ui.Signal[string]
	Amount      *Calculator
	Freq        *ui.Signal[rules.RecurringFreq]
	Interval    *ui.Signal[int]
	Weekdays    *ui.Signal[[]int]
	MonthDays   *ui.Signal[[]int]
	YearDate    *ui.Signal[string]
	Start       *ui.Signal[string]
	EndKind     *ui.Signal[rules.RecurringEndKind]
	EndDate     *ui.Signal[string]
	EndCount    *ui.Signal[int]
	Change      *ui.Signal[FormChange]

	cursor   *ui.Signal[ruleCursor]
	base     rules.RecurringRule
	settings rules.Settings
	today    *ui.Signal[string]
}

const yearDateYear = "2028"

func (a *App) NewRecurring() {
	s := a.settingsBase.Peek()
	today := a.today.Peek()
	start := ShiftDay(today, 1)
	t, _ := time.Parse(time.DateOnly, today)
	r := rules.RecurringRule{
		Kind: rules.KindExpense, Freq: rules.FreqMonthly, Interval: 1, StartDate: start, EndKind: rules.EndNever,
		Weekdays: []int{isoWeekday(t.Weekday())}, MonthDays: []int{t.Day()}, YearMonth: int(t.Month()), YearDay: t.Day(),
		EndCount: defaultEndCount,
	}
	f := newRecurringForm(s, a.today, r)
	f.Subcategory.Set(f.firstSubcategory(rules.KindExpense))
	if acc := f.AccountChoices(); len(acc) > 0 {
		f.Account.Set(acc[0].ID)
	}
	a.RecurringState.RecurringForm.Set(f)
}

func (a *App) EditRecurring(id string) {
	s := a.settingsBase.Peek()
	for _, r := range s.RecurringRules {
		if r.ID == id {
			f := newRecurringForm(s, a.today, r)
			f.ID = r.ID
			if r.Amount > 0 {
				f.Amount.setShowing(r.Currency, r.Amount, false)
			}
			a.RecurringState.RecurringForm.Set(f)
			return
		}
	}
}

func (a *App) CloseRecurringForm() { a.RecurringState.RecurringForm.Set(nil) }

func defaultEndDate(today string) string {
	year, _ := strconv.Atoi(today[:4])
	return strconv.Itoa(year+1) + "-12-31"
}

func isoWeekday(d time.Weekday) int { return (int(d)+6)%7 + 1 }

func newRecurringForm(s rules.Settings, today *ui.Signal[string], r rules.RecurringRule) *RecurringForm {
	endDate, endCount := r.EndDate, r.EndCount
	if endDate == "" {
		endDate = defaultEndDate(today.Peek())
	}
	if endCount < 1 {
		endCount = max(defaultEndCount, r.GeneratedCount+1)
	}
	weekdays, monthDays := r.Weekdays, r.MonthDays
	t, _ := time.Parse(time.DateOnly, r.StartDate)
	if len(weekdays) == 0 {
		weekdays = []int{isoWeekday(t.Weekday())}
	}
	if len(monthDays) == 0 {
		monthDays = []int{t.Day()}
	}
	month, day := r.YearMonth, r.YearDay
	if month < 1 || day < 1 {
		month, day = int(t.Month()), t.Day()
	}
	return &RecurringForm{
		Kind:        ui.NewSignal(r.Kind),
		Subcategory: ui.NewSignal(r.SubcategoryID),
		Account:     ui.NewSignal(r.AccountID),
		ToAccount:   ui.NewSignal(r.ToAccountID),
		Merchant:    ui.NewSignal(r.MerchantID),
		Item:        ui.NewSignal(r.Item),
		Amount:      newCalculator(cmp.Or(r.Currency, rules.HomeCurrency)),
		Freq:        ui.NewSignal(r.Freq),
		Interval:    ui.NewSignal(max(1, r.Interval)),
		Weekdays:    ui.NewSignalFunc(sortedUnique(weekdays), slices.Equal[[]int]),
		MonthDays:   ui.NewSignalFunc(sortedUnique(monthDays), slices.Equal[[]int]),
		YearDate:    ui.NewSignal(yearDateYear + "-" + twoDigits(month) + "-" + twoDigits(day)),
		Start:       ui.NewSignal(r.StartDate),
		EndKind:     ui.NewSignal(r.EndKind),
		EndDate:     ui.NewSignal(endDate),
		EndCount:    ui.NewSignal(endCount),
		Change:      ui.NewSignal(FormChange{}),
		cursor:      ui.NewSignal(cursorOf(r)),
		base:        r,
		settings:    s,
		today:       today,
	}
}

type ruleCursor struct {
	lastGenerated string
	generated     int
	stopped       bool
	resumedFrom   string
	start         string
}

func cursorOf(r rules.RecurringRule) ruleCursor {
	return ruleCursor{lastGenerated: r.LastGenerated, generated: r.GeneratedCount, stopped: r.Stopped, resumedFrom: r.ResumedFrom, start: r.StartDate}
}

func (f *RecurringForm) Stopped() bool { return f.cursor.Get().stopped }

func (a *App) followRecurringCursor(s rules.Settings) {
	f := a.RecurringState.RecurringForm.Peek()
	if f == nil || !f.Editing() {
		return
	}
	for _, r := range s.RecurringRules {
		if r.ID == f.ID {
			f.cursor.Set(cursorOf(r))
		}
	}
}

func (f *RecurringForm) made() int { return f.cursor.Get().generated }

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func (f *RecurringForm) Editing() bool { return f.ID != "" }

func (f *RecurringForm) Title() string {
	if f.Editing() {
		return "修改定期交易"
	}
	return "新增定期交易"
}

func (f *RecurringForm) accounts() map[string]rules.PaymentAccount { return accountsByID(f.settings) }

func accountsByID(s rules.Settings) map[string]rules.PaymentAccount {
	out := map[string]rules.PaymentAccount{}
	for _, p := range s.PaymentAccounts {
		out[p.ID] = p
	}
	return out
}

func (f *RecurringForm) usableAccount(p rules.PaymentAccount, keep string) bool {
	return p.Kind != rules.AccountInvestment && (!p.Archived || p.ID == keep)
}

func (f *RecurringForm) AccountChoices() []Choice {
	keep := f.base.AccountID
	var out []Choice
	for _, p := range sortedAccounts(f.settings) {
		if f.usableAccount(p, keep) {
			out = append(out, Choice{ID: p.ID, Name: p.Name})
		}
	}
	return out
}

func (f *RecurringForm) ToAccountChoices() []Choice {
	from := f.accounts()[f.Account.Get()]
	keep := f.base.ToAccountID
	var out []Choice
	for _, p := range sortedAccounts(f.settings) {
		if p.ID != from.ID && p.Currency == from.Currency && f.usableAccount(p, keep) {
			out = append(out, Choice{ID: p.ID, Name: p.Name})
		}
	}
	return out
}

func sortedAccounts(s rules.Settings) []rules.PaymentAccount {
	out := slices.Clone(s.PaymentAccounts)
	slices.SortStableFunc(out, func(x, y rules.PaymentAccount) int { return cmp.Compare(x.SortOrder, y.SortOrder) })
	return out
}

type SubcategoryGroup struct {
	Name    string
	Choices []SubcategoryChoice
}

type SubcategoryChoice struct {
	ID, Name, Icon string
	Swatch         int
}

func (f *RecurringForm) SubcategoryGroups() []SubcategoryGroup {
	kind := f.Kind.Get()
	keep := f.base.SubcategoryID
	cats := slices.Clone(f.settings.Categories)
	slices.SortStableFunc(cats, func(x, y rules.Category) int { return cmp.Compare(x.SortOrder, y.SortOrder) })
	subs := slices.Clone(f.settings.Subcategories)
	slices.SortStableFunc(subs, func(x, y rules.Subcategory) int { return cmp.Compare(x.SortOrder, y.SortOrder) })
	var out []SubcategoryGroup
	for _, c := range cats {
		if c.Kind != kind {
			continue
		}
		g := SubcategoryGroup{Name: c.Name}
		for _, sub := range subs {
			if sub.CategoryID != c.ID || sub.IsSystem || ((sub.Archived || c.Archived) && sub.ID != keep) {
				continue
			}
			g.Choices = append(g.Choices, SubcategoryChoice{ID: sub.ID, Name: sub.Name, Icon: sub.Icon, Swatch: sub.Swatch})
		}
		if len(g.Choices) > 0 {
			out = append(out, g)
		}
	}
	return out
}

func (f *RecurringForm) firstSubcategory(kind rules.Kind) string {
	prev := f.Kind.Peek()
	f.Kind.Set(kind)
	groups := ui.Untrack(f.SubcategoryGroups)
	f.Kind.Set(prev)
	if len(groups) == 0 {
		return ""
	}
	return groups[0].Choices[0].ID
}

func (f *RecurringForm) MerchantChoices() []Choice {
	out := []Choice{{ID: "", Name: "無"}}
	for _, m := range f.settings.Merchants {
		out = append(out, Choice{ID: m.ID, Name: m.Name})
	}
	return out
}

func (f *RecurringForm) SetKind(k rules.Kind) {
	if k == f.Kind.Peek() {
		return
	}
	if k != rules.KindTransfer {
		sub := f.firstSubcategory(k)
		if k == f.base.Kind && f.base.SubcategoryID != "" {
			sub = f.base.SubcategoryID
		}
		f.Subcategory.Set(sub)
	}
	f.Kind.Set(k)
	f.fitToAccount()
}

func (f *RecurringForm) ChooseSubcategory(id string) { f.Subcategory.Set(id) }

func (f *RecurringForm) ChooseAccount(id string) {
	f.Account.Set(id)
	f.fitToAccount()
}

func (f *RecurringForm) ChooseToAccount(id string) { f.ToAccount.Set(id) }

func (f *RecurringForm) ChooseMerchant(id string) { f.Merchant.Set(id) }

func (f *RecurringForm) fitToAccount() {
	if f.Kind.Peek() != rules.KindTransfer {
		return
	}
	choices := ui.Untrack(f.ToAccountChoices)
	if slices.ContainsFunc(choices, func(c Choice) bool { return c.ID == f.ToAccount.Peek() }) {
		return
	}
	to := ""
	if len(choices) > 0 {
		to = choices[0].ID
	}
	f.ToAccount.Set(to)
}

func (f *RecurringForm) currency() string {
	id := f.Account.Get()
	if id == f.base.AccountID && f.base.Currency != "" && f.Kind.Get() != rules.KindTransfer {
		return f.base.Currency
	}
	if p, ok := f.accounts()[id]; ok {
		return p.Currency
	}
	return rules.HomeCurrency
}

func (f *RecurringForm) SubcategoryText() string {
	for _, sub := range f.settings.Subcategories {
		if sub.ID == f.Subcategory.Get() {
			return sub.Name
		}
	}
	return "選擇子類別"
}

func (f *RecurringForm) SubcategoryLook() (icon string, swatch int) {
	return namesOf(f.settings).style(f.Subcategory.Get())
}

func (f *RecurringForm) accountName(id string) string {
	if p, ok := f.accounts()[id]; ok {
		return p.Name
	}
	return "選擇帳戶"
}

func (f *RecurringForm) AccountText() string   { return f.accountName(f.Account.Get()) }
func (f *RecurringForm) ToAccountText() string { return f.accountName(f.ToAccount.Get()) }

func (f *RecurringForm) MerchantText() string {
	for _, m := range f.settings.Merchants {
		if m.ID == f.Merchant.Get() {
			return m.Name
		}
	}
	return "無"
}

func (f *RecurringForm) ItemBlank() bool { return strings.TrimSpace(f.Item.Get()) == "" }

func (f *RecurringForm) ItemText() string { return cmp.Or(strings.TrimSpace(f.Item.Get()), "無") }

func (f *RecurringForm) AmountText() string {
	if f.Amount.Blank() {
		return "輸入金額"
	}
	amount := f.Amount.amount()
	if f.Kind.Get() == rules.KindExpense {
		amount = -amount
	}
	return FormatAmount(amount, f.currency())
}

func (f *RecurringForm) StepInterval(delta int) { f.Interval.Set(max(1, f.Interval.Peek()+delta)) }

func (f *RecurringForm) IntervalText() string {
	unit := map[rules.RecurringFreq]string{rules.FreqWeekly: "週", rules.FreqMonthly: "個月", rules.FreqYearly: "年"}[f.Freq.Get()]
	return "每 " + strconv.Itoa(f.Interval.Get()) + " " + unit
}

func toggled(list []int, v int) []int {
	if slices.Contains(list, v) {
		return slices.DeleteFunc(slices.Clone(list), func(x int) bool { return x == v })
	}
	return sortedUnique(append(slices.Clone(list), v))
}

func (f *RecurringForm) ToggleWeekday(d int)   { f.Weekdays.Set(toggled(f.Weekdays.Peek(), d)) }
func (f *RecurringForm) ToggleMonthDay(d int)  { f.MonthDays.Set(toggled(f.MonthDays.Peek(), d)) }
func (f *RecurringForm) WeekdayOn(d int) bool  { return slices.Contains(f.Weekdays.Get(), d) }
func (f *RecurringForm) MonthDayOn(d int) bool { return slices.Contains(f.MonthDays.Get(), d) }
func (f *RecurringForm) ShiftYearDate(days int) {
	f.YearDate.Set(yearDateYear + ShiftDay(f.YearDate.Peek(), days)[4:])
}
func (f *RecurringForm) MinCount() int { return max(1, f.made()+1) }
func (f *RecurringForm) StepCount(delta int) {
	f.EndCount.Set(max(f.MinCount(), f.EndCount.Peek()+delta))
}
func (f *RecurringForm) CountText() string { return strconv.Itoa(f.EndCount.Get()) + " 次" }

func (f *RecurringForm) YearDateText() string {
	t, err := time.Parse(time.DateOnly, f.YearDate.Get())
	if err != nil {
		return f.YearDate.Get()
	}
	return strconv.Itoa(int(t.Month())) + " 月 " + strconv.Itoa(t.Day()) + " 日"
}

func (f *RecurringForm) Rule() rules.RecurringRule {
	r := f.base
	c := f.cursor.Get()
	r.LastGenerated, r.GeneratedCount, r.Stopped, r.ResumedFrom = c.lastGenerated, c.generated, c.stopped, c.resumedFrom
	r.ID = f.ID
	r.Kind = f.Kind.Get()
	r.AccountID = f.Account.Get()
	r.Item = strings.TrimSpace(f.Item.Get())
	r.Amount = f.Amount.amount()
	r.Currency = f.currency()
	r.Freq = f.Freq.Get()
	r.Interval = f.Interval.Get()
	r.Weekdays, r.MonthDays, r.YearMonth, r.YearDay = nil, nil, 0, 0
	switch r.Freq {
	case rules.FreqWeekly:
		r.Weekdays = slices.Clone(f.Weekdays.Get())
	case rules.FreqMonthly:
		r.MonthDays = slices.Clone(f.MonthDays.Get())
	case rules.FreqYearly:
		if t, err := time.Parse(time.DateOnly, f.YearDate.Get()); err == nil {
			r.YearMonth, r.YearDay = int(t.Month()), t.Day()
		}
	}
	r.StartDate = f.Start.Get()
	r.EndKind, r.EndDate, r.EndCount = f.EndKind.Get(), "", 0
	switch r.EndKind {
	case rules.EndUntil:
		r.EndDate = f.EndDate.Get()
	case rules.EndCount:
		r.EndCount = f.EndCount.Get()
	}
	if r.Kind == rules.KindTransfer {
		r.ToAccountID, r.SubcategoryID, r.MerchantID, r.PaymentMethod = f.ToAccount.Get(), "", "", ""
		return r
	}
	r.ToAccountID = ""
	r.SubcategoryID, r.MerchantID = f.Subcategory.Get(), f.Merchant.Get()
	r.PaymentMethod = ""
	if r.Kind == rules.KindExpense {
		r.PaymentMethod = rules.FitMethod(f.accounts()[r.AccountID].Kind, f.base.PaymentMethod)
	}
	return r
}

func (f *RecurringForm) Name() string { return ruleTitle(f.settings, f.Rule()) }

func (f *RecurringForm) daysPicked() bool {
	switch f.Freq.Get() {
	case rules.FreqWeekly:
		return len(f.Weekdays.Get()) > 0
	case rules.FreqMonthly:
		return len(f.MonthDays.Get()) > 0
	}
	return true
}

func (f *RecurringForm) CanSave() bool {
	return !f.Stopped() && f.EndProblem() == "" && !f.Amount.Blank() && f.Amount.amount() > 0 && f.daysPicked() && f.Change.Get().State != ChangeSending
}

func (f *RecurringForm) PastDates() []string {
	if f.Stopped() || !f.daysPicked() {
		return nil
	}
	return rules.DueScheduledDates(f.Rule(), f.today.Get(), nil)
}

func (f *RecurringForm) PastCount() int { return len(f.PastDates()) }

func (f *RecurringForm) PastNote() string {
	if n := f.PastCount(); n > 0 {
		if f.Editing() {
			return "有排定日已經過了：儲存時補上 " + strconv.Itoa(n) + " 筆"
		}
		return "開始日在過去：儲存時補上 " + strconv.Itoa(n) + " 筆"
	}
	if f.made() > 0 {
		return "已產生 " + strconv.Itoa(f.made()) + " 次"
	}
	return ""
}

func (f *RecurringForm) scheduleFrom() string { return max(ShiftDay(f.today.Get(), 1), f.Start.Get()) }

func (f *RecurringForm) EndProblem() string {
	if f.EndKind.Get() == rules.EndUntil && f.EndDate.Get() < f.Start.Get() {
		return "結束日不能早於開始日"
	}
	return ""
}

func (f *RecurringForm) next() string {
	if f.Stopped() || !f.daysPicked() {
		return ""
	}
	return nextScheduled(f.Rule(), f.scheduleFrom())
}

func (f *RecurringForm) NextText() string {
	switch next := f.next(); {
	case f.Stopped():
		return "已停止"
	case next == "":
		return "沒有下一次"
	default:
		return DateTitle(next, f.today.Get())
	}
}

func (f *RecurringForm) HasSchedule() bool { return f.next() != "" }

type ScheduleMonth struct {
	Month, Title, Count string
	Dates               []string
}

func (f *RecurringForm) Schedule() []ScheduleMonth {
	if f.Stopped() || !f.daysPicked() {
		return nil
	}
	var out []ScheduleMonth
	next := f.next()
	if next == "" {
		return nil
	}
	for _, d := range rules.PreviewScheduledDates(f.Rule(), next, scheduleMonths, scheduleYears) {
		month := MonthOf(d)
		if n := len(out); n == 0 || out[n-1].Month != month {
			out = append(out, ScheduleMonth{Month: month, Title: MonthLabel(month)})
		}
		m := &out[len(out)-1]
		m.Dates = append(m.Dates, d)
		m.Count = strconv.Itoa(len(m.Dates)) + " 次"
	}
	return out
}

func (f *RecurringForm) SaveToast() string {
	name := "「" + f.Name() + "」"
	switch {
	case f.PastCount() > 0:
		return "已記上 " + strconv.Itoa(f.PastCount()) + " 筆" + name
	case f.Editing():
		return "已儲存" + name
	}
	return "已新增" + name
}

func (a *App) RecurringSave(now time.Time) (Submission, bool) {
	f := a.RecurringState.RecurringForm.Peek()
	if f == nil || ui.Untrack(f.Stopped) {
		return Submission{}, false
	}
	if equalsWhereWaiting(f.Amount) || !ui.Untrack(f.CanSave) {
		return Submission{}, false
	}
	r := ui.Untrack(f.Rule)
	if r.ID == "" {
		r.ID = NewID()
	}
	save := rules.SaveRecurringRule{Rule: r}
	if err := validateChange(a.settingsBase.Peek(), save); err != nil {
		return a.changeFailed(f.Change, errorText(err))
	}
	changes := []rules.Change{save}
	var later []rules.RateDay
	for _, d := range ui.Untrack(f.PastDates) {
		e, err := r.EntryOn(d)
		if err != nil {
			return a.changeFailed(f.Change, errorText(err))
		}
		changes = append(changes, rules.NewTransaction{TxID: NewID(), Entry: e, CreatedAt: now, RecurringID: r.ID, ScheduledDate: d})
		if r.Currency != rules.HomeCurrency {
			later = append(later, rules.RateDay{Currency: r.Currency, Date: d})
		}
	}
	sub, ok := a.sendChanges(f.Change, changes...)
	sub.Unavailable = later
	return sub, ok
}

func (a *App) RecurringStop() (Submission, bool) {
	f := a.RecurringState.RecurringForm.Peek()
	if f == nil || !f.Editing() || ui.Untrack(f.Stopped) {
		return Submission{}, false
	}
	return a.sendChanges(f.Change, rules.StopRecurringRule{ID: f.ID})
}

func (a *App) RecurringResume() (Submission, bool) {
	f := a.RecurringState.RecurringForm.Peek()
	if f == nil || !f.Editing() || !ui.Untrack(f.Stopped) {
		return Submission{}, false
	}
	from := max(ShiftDay(a.today.Peek(), 1), f.cursor.Peek().start)
	return a.sendChanges(f.Change, rules.ResumeRecurringRule{ID: f.ID, ResumedFrom: from})
}
