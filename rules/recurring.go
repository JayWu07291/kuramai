package rules

import (
	"iter"
	"slices"
	"time"
)

type RecurringFreq string

const (
	FreqWeekly  RecurringFreq = "weekly"
	FreqMonthly RecurringFreq = "monthly"
	FreqYearly  RecurringFreq = "yearly"
)

type RecurringEndKind string

const (
	EndNever RecurringEndKind = "never"
	EndUntil RecurringEndKind = "until"
	EndCount RecurringEndKind = "count"
)

type RecurringRule struct {
	ID             string
	Kind           Kind
	SubcategoryID  string
	AccountID      string
	ToAccountID    string
	PaymentMethod  PaymentMethod
	MerchantID     string
	Item           string
	Amount         int64
	Currency       string
	TagIDs         []string
	Note           string
	Freq           RecurringFreq
	Interval       int
	Weekdays       []int
	MonthDays      []int
	YearMonth      int
	YearDay        int
	StartDate      string
	EndKind        RecurringEndKind
	EndDate        string
	EndCount       int
	Stopped        bool
	ResumedFrom    string
	LastGenerated  string
	GeneratedCount int
}

const lastScheduledYear = 9999

func DueScheduledDates(r RecurringRule, today string, existing map[string]bool) []string {
	if r.Stopped {
		return nil
	}
	var out []string
	for d := range r.schedule() {
		if d > today {
			break
		}
		if !existing[d] {
			out = append(out, d)
		}
	}
	return out
}

func PreviewScheduledDates(r RecurringRule, fromDate string, maxMonths, maxYears int) []string {
	from, err := time.Parse(time.DateOnly, fromDate)
	if r.Stopped || err != nil {
		return nil
	}
	limit := from.AddDate(maxYears, 0, 0).Format(time.DateOnly)
	var out []string
	months := map[string]bool{}
	for d := range r.schedule() {
		if d < fromDate {
			continue
		}
		if d >= limit || (!months[d[:7]] && len(months) == maxMonths) {
			break
		}
		months[d[:7]] = true
		out = append(out, d)
	}
	return out
}

func (r RecurringRule) finished() bool {
	for range r.schedule() {
		return false
	}
	return true
}

func (r RecurringRule) schedule() iter.Seq[string] {
	return func(yield func(string) bool) {
		lower := max(r.StartDate, r.ResumedFrom)
		count := r.GeneratedCount
		for t := range r.candidates() {
			d := t.Format(time.DateOnly)
			if d < lower || d <= r.LastGenerated {
				continue
			}
			if (r.EndKind == EndUntil && d > r.EndDate) || (r.EndKind == EndCount && count >= r.EndCount) {
				return
			}
			count++
			if !yield(d) {
				return
			}
		}
	}
}

func (r RecurringRule) candidates() iter.Seq[time.Time] {
	return func(yield func(time.Time) bool) {
		start, err := time.Parse(time.DateOnly, r.StartDate)
		if err != nil || r.Interval < 1 {
			return
		}
		for k := 0; ; k += r.Interval {
			var dates []time.Time
			switch r.Freq {
			case FreqWeekly:
				monday := start.AddDate(0, 0, -(int(start.Weekday())+6)%7+7*k)
				for _, wd := range sortedIn(r.Weekdays, 1, 7) {
					dates = append(dates, monday.AddDate(0, 0, wd-1))
				}
			case FreqMonthly:
				month := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, k, 0)
				for _, day := range sortedIn(r.MonthDays, 1, 31) {
					dates = append(dates, clampedDate(month.Year(), month.Month(), day))
				}
			case FreqYearly:
				if r.YearMonth >= 1 && r.YearMonth <= 12 && r.YearDay >= 1 {
					dates = append(dates, clampedDate(start.Year()+k, time.Month(r.YearMonth), r.YearDay))
				}
			}
			if len(dates) == 0 {
				return
			}
			for _, d := range slices.CompactFunc(dates, time.Time.Equal) {
				if d.Year() > lastScheduledYear || !yield(d) {
					return
				}
			}
		}
	}
}

func clampedDate(year int, month time.Month, day int) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(year, month, min(day, last), 0, 0, 0, 0, time.UTC)
}

func sortedIn(values []int, lo, hi int) []int {
	var out []int
	for _, v := range values {
		if v >= lo && v <= hi {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
