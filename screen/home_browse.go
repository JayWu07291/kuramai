package screen

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
)

type StreakChip struct {
	Count, Label string
	Days         int
	Known, Today bool
}

func (a *App) StreakChip() StreakChip {
	if !a.HomeState.streakReceived.Get() {
		return StreakChip{Count: "–", Label: "連續記帳天數還沒讀到"}
	}
	st := a.HomeState.Streak.Get()
	c := StreakChip{Count: strconv.Itoa(st.Days), Days: st.Days, Known: true, Today: st.RecordedToday}
	c.Label = "連續記帳 " + c.Count + " 天，今天還沒記帳"
	if c.Today {
		c.Label = "連續記帳 " + c.Count + " 天，今天已記帳"
	}
	return c
}

func (h Home) Summary() string {
	return "月支出 " + h.Expense.Text + "・月收入 " + h.Income.Text
}

type RingMode int

const (
	RingBalance RingMode = iota
	RingBudget
)

type Ring struct {
	Mode                      RingMode
	Label, Big, Small         string
	Danger, Muted, Over, Near bool
	ExpenseShare, IncomeShare float32
	Used                      float32
}

func (a *App) ToggleRing() {
	if a.HomeState.RingMode.Peek() == RingBalance {
		a.HomeState.RingMode.Set(RingBudget)
		return
	}
	a.HomeState.RingMode.Set(RingBalance)
}

func (a *App) Ring() Ring {
	mode := a.HomeState.RingMode.Get()
	home := a.HomeState.Home.Get()
	month := a.HomeState.Month.Get()
	thisMonth := a.thisMonth.Get()
	r := Ring{Mode: mode, Big: Unknown}
	b := a.BudgetState.Budget.Get()
	budgetShown := home.Ready && b != nil && b.Month == month
	if home.Ready {
		expense, income := max(0, a.HomeState.homeData.Expense), max(0, a.HomeState.homeData.Income)
		if both := expense + income; both > 0 {
			r.ExpenseShare = float32(expense) / float32(both)
			r.IncomeShare = 1 - r.ExpenseShare
		}
	}
	if budgetShown && b.TotalLimit > 0 {
		r.Used = min(1, float32(b.TotalSpent)/float32(b.TotalLimit))
		r.Over = b.TotalSpent > b.TotalLimit
	}
	if mode == RingBalance {
		r.Label = "月結餘"
		if home.Ready {
			r.Big = home.Balance.Text
		}
		return r
	}
	r.Label = "剩餘預算"
	if !budgetShown {
		return r
	}
	if b.TotalLimit <= 0 {
		r.Label, r.Big, r.Small, r.Muted = "預算", "還沒有預算", "在設定裡設定預算", true
		return r
	}
	limit := "預算 " + FormatAmount(b.TotalLimit, rules.HomeCurrency)
	if b.TotalSpent > b.TotalLimit {
		r.Label, r.Big, r.Small, r.Danger = "超出預算", FormatAmount(b.TotalSpent-b.TotalLimit, rules.HomeCurrency), limit, true
		return r
	}
	r.Big, r.Small = FormatAmount(b.Remaining, rules.HomeCurrency), limit
	if b.AlertLevel == rules.BudgetFullAlert {
		r.Label, r.Danger = "剩餘預算・已用 "+percentText(b.TotalSpent, b.TotalLimit), true
		return r
	}
	if b.AlertLevel == rules.BudgetNearAlert {
		r.Near, r.Label = true, "剩餘預算・已用 "+percentText(b.TotalSpent, b.TotalLimit)
	}
	if month == thisMonth {
		r.Small = "每日可用 " + FormatAmount(wholeDollars(b.DailyAvailable), rules.HomeCurrency)
	}
	return r
}

func wholeDollars(amount int64) int64 { return amount / rules.AmountScale * rules.AmountScale }

func (a *App) ThisMonth() string { return a.thisMonth.Get() }

func (a *App) CanShowMonth(month string) bool { return month <= a.thisMonth.Get() }

type CalendarDay struct {
	Date, Day     string
	Net           Money
	Today, Future bool
}

type Calendar struct {
	Weeks  [6][7]CalendarDay
	Picked string
	Day    HomeDay
}

func (a *App) ToggleCalendar() { a.HomeState.CalendarOpen.Set(!a.HomeState.CalendarOpen.Peek()) }

func (a *App) PickDay(date string) { a.HomeState.PickedDay.Set(date) }

func (a *App) PickedCalendarDay() string {
	picked := a.HomeState.PickedDay.Get()
	month := a.HomeState.Month.Get()
	switch {
	case picked != "" && MonthOf(picked) == month:
		return picked
	case month == a.thisMonth.Get():
		return a.today.Get()
	}
	return month + "-01"
}

func (a *App) MonthCalendarDays() [6][7]CalendarDay {
	home := a.HomeState.Home.Get()
	month := a.HomeState.Month.Get()
	today := a.today.Get()
	nets := map[string]Money{}
	for _, d := range home.Days {
		if d.Total != nil {
			nets[d.Date] = shortNet(d.Net)
		}
	}
	var weeks [6][7]CalendarDay
	for w, week := range MonthWeeks(month) {
		for i, date := range week {
			if date == "" {
				continue
			}
			day, _ := strconv.Atoi(date[8:])
			weeks[w][i] = CalendarDay{Date: date, Day: strconv.Itoa(day), Net: nets[date], Today: date == today, Future: date > today}
		}
	}
	return weeks
}

func (a *App) MonthCalendar() Calendar {
	c := Calendar{Picked: a.PickedCalendarDay(), Weeks: a.MonthCalendarDays()}
	for _, d := range a.HomeState.Home.Get().Days {
		if d.Date == c.Picked {
			c.Day = d
			break
		}
	}
	if c.Day.Date == "" {
		c.Day = HomeDay{Date: c.Picked, Label: dayLabel(c.Picked)}
	}
	return c
}

func MonthWeeks(month string) [6][7]string {
	var out [6][7]string
	first, err := time.Parse(monthLayout, month)
	if err != nil {
		return out
	}
	start := int(first.Weekday())
	for d := first; d.Month() == first.Month(); d = d.AddDate(0, 0, 1) {
		i := start + d.Day() - 1
		out[i/7][i%7] = d.Format(time.DateOnly)
	}
	return out
}

func (n names) net(t rules.TransactionRow) int64 {
	if t.SubcategoryID == nil {
		return 0
	}
	switch n.subcategories[*t.SubcategoryID].Kind {
	case rules.KindIncome:
		return t.SubcatAmount
	case rules.KindExpense:
		return -t.SubcatAmount
	}
	return 0
}

func shortNet(amount int64) Money {
	if amount == 0 {
		return Money{}
	}
	text := formatNumber(amount)
	if amount > 0 {
		text = "+" + text
	}
	return withTone(Money{Text: text}, amount)
}

type SearchGroup struct {
	Key, Head, Total string
	Rows             []HomeRow
}

func (a *App) OpenSearch() { a.HomeState.SearchOpen.Set(true) }

func (a *App) CloseSearch() {
	a.HomeState.SearchOpen.Set(false)
	a.HomeState.SearchQuery.Set("")
	a.HomeState.Search.Set(SearchResults{})
}

func (a *App) SearchFor(query string) (string, bool) {
	q := strings.TrimSpace(query)
	if q == a.HomeState.SearchQuery.Peek() {
		if q == "" || (a.HomeState.Search.Peek().Ready && !a.ledger.behind(a.ledger.searchAt)) {
			return q, false
		}
		a.HomeState.Search.Set(SearchResults{})
		return q, true
	}
	a.ledger.searchAt = coverage{}
	a.HomeState.SearchQuery.Set(q)
	if q == "" {
		a.HomeState.Search.Set(SearchResults{})
		return "", false
	}
	a.HomeState.Search.Set(SearchResults{})
	return q, true
}

func (a *App) SetSearchResults(query string, rows []view.TransactionView) {
	a.ShowSearch(BuildSearch(query, rows, a.settingsBase.Peek()))
}

func (a *App) ShowSearch(r SearchResults) {
	if r.Query != a.HomeState.SearchQuery.Peek() {
		return
	}
	a.ledger.received(&a.ledger.searchAt)
	a.HomeState.Search.Set(r)
}

func (a *App) LedgerSettings() rules.Settings { return a.settingsBase.Get() }

func (a *App) HasPaymentAccounts() bool {
	for _, p := range a.settingsBase.Get().PaymentAccounts {
		if !p.Archived {
			return true
		}
	}
	return false
}

func (a *App) SearchFailed(query string, err error) {
	if query != a.HomeState.SearchQuery.Peek() {
		return
	}
	a.ledger.failed(&a.ledger.searchAt)
	a.HomeState.Search.Set(SearchResults{Query: query, Ready: true, Error: errorText(err)})
}

func BuildSearch(query string, rows []view.TransactionView, s rules.Settings) SearchResults {
	out := SearchResults{Query: query, Rows: rows, Ready: true}
	r := &out
	n := namesOf(s)
	var sum int64
	counts := map[string]int{}
	sums := map[string]int64{}
	for _, tv := range r.Rows {
		t := tv.Row
		if _, ok := n.subcategories[subcategoryOf(t)]; t.SubcategoryID != nil && !ok {
			return SearchResults{Query: query, Rows: rows, Ready: true, Error: errMissingSubcategoryInSearch.Error()}
		}
		month := MonthOf(t.Date)
		rows, err := rowsOf(t, n)
		if err != nil {
			r.Error = errorText(err)
			continue
		}
		row := rows[0]
		row.Detail = dayLabel(t.Date)
		if g := len(r.Groups); g == 0 || r.Groups[g-1].Key != month {
			r.Groups = append(r.Groups, SearchGroup{Key: month, Head: MonthLabel(month)})
		}
		g := &r.Groups[len(r.Groups)-1]
		g.Rows = append(g.Rows, row)
		c := n.net(t)
		counts[month]++
		sums[month] += c
		sum += c
	}
	for i := range r.Groups {
		g := &r.Groups[i]
		g.Total = fmt.Sprintf("%d 筆・%s", counts[g.Key], FormatAmount(sums[g.Key], rules.HomeCurrency))
	}
	r.Count = fmt.Sprintf("%d 筆", len(r.Rows))
	r.Total = "合計 " + FormatAmount(sum, rules.HomeCurrency)
	return out
}

var errMissingSubcategoryInSearch = errors.New("有交易的子類別不在分類中，搜尋結果的金額先不顯示")

var errNotShown = errors.New("這筆交易不在畫面上，請重新讀取")

func (a *App) DeleteTransaction(id string) (Submission, error) {
	tx, ok := a.shownTransaction(id)
	if !ok || !a.settingsReady.Peek() {
		return Submission{}, errNotShown
	}
	c := rules.DeleteTransaction{TxID: id}
	if err := validateChange(a.settingsBase.Peek(), c, tx); err != nil {
		return Submission{}, errors.New(errorText(err))
	}
	return Submission{ID: NewID(), Changes: []rules.Change{c}}, nil
}

func (a *App) shownTransaction(id string) (rules.TransactionRow, bool) {
	for _, d := range a.HomeState.homeData.Days {
		for _, tv := range d.Transactions {
			if tv.Row.ID == id {
				return tv.Row, true
			}
		}
	}
	for _, tv := range a.HomeState.Search.Peek().Rows {
		if tv.Row.ID == id {
			return tv.Row, true
		}
	}
	if d := a.AccountsState.AccountDetail.Peek(); d != nil {
		for _, g := range d.MonthGroups {
			for _, tv := range g.Transactions {
				if tv.Row.ID == id {
					return tv.Row, true
				}
			}
		}
	}
	for _, tv := range a.StatsState.StatsDrill.Peek().Rows {
		if tv.Row.ID == id {
			return tv.Row, true
		}
	}
	return rules.TransactionRow{}, false
}
