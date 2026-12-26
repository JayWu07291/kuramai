package rules_test

import (
	"slices"
	"testing"

	"github.com/JayWu07291/kuramai/rules"
)

func weekly(start string, interval int, weekdays ...int) rules.RecurringRule {
	return rules.RecurringRule{Freq: rules.FreqWeekly, Interval: interval, Weekdays: weekdays, StartDate: start, EndKind: rules.EndNever}
}

func monthly(start string, interval int, days ...int) rules.RecurringRule {
	return rules.RecurringRule{Freq: rules.FreqMonthly, Interval: interval, MonthDays: days, StartDate: start, EndKind: rules.EndNever}
}

func yearly(start string, interval, month, day int) rules.RecurringRule {
	return rules.RecurringRule{Freq: rules.FreqYearly, Interval: interval, YearMonth: month, YearDay: day, StartDate: start, EndKind: rules.EndNever}
}

func assertDates(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("排定日是 %v，要 %v", got, want)
	}
}

func TestEveryNWeeksCountsFromTheMondayOfTheStartWeek(t *testing.T) {
	t.Parallel()
	r := weekly("2026-11-04", 2, 5, 1)
	assertDates(t, rules.DueScheduledDates(r, "2026-12-01", nil), "2026-11-06", "2026-11-16", "2026-11-20", "2026-11-30")
}

func TestEveryNMonthsMovesMissingDaysToTheMonthEndOnce(t *testing.T) {
	t.Parallel()
	assertDates(t, rules.DueScheduledDates(monthly("2027-01-01", 1, 31, 29, 30), "2027-03-29", nil),
		"2027-01-29", "2027-01-30", "2027-01-31", "2027-02-28", "2027-03-29")
	assertDates(t, rules.DueScheduledDates(monthly("2028-02-01", 1, 29, 30, 31), "2028-02-29", nil), "2028-02-29")
}

func TestEveryNMonthsSkipsDaysBeforeTheStartDate(t *testing.T) {
	t.Parallel()
	assertDates(t, rules.DueScheduledDates(monthly("2026-11-20", 3, 15), "2027-06-01", nil), "2027-02-15", "2027-05-15")
}

func TestEveryNYearsSkipsTheStartYearWhenTheDayHasPassed(t *testing.T) {
	t.Parallel()
	assertDates(t, rules.DueScheduledDates(yearly("2026-03-01", 2, 2, 29), "2031-01-01", nil), "2028-02-29", "2030-02-28")
}

func TestUntilEndIncludesTheEndDate(t *testing.T) {
	t.Parallel()
	r := monthly("2026-11-01", 1, 1)
	r.EndKind, r.EndDate = rules.EndUntil, "2027-01-01"
	assertDates(t, rules.DueScheduledDates(r, "2027-06-01", nil), "2026-11-01", "2026-12-01", "2027-01-01")
}

func TestCountEndIncludesAlreadyGeneratedAndSkippedDates(t *testing.T) {
	t.Parallel()
	r := monthly("2026-11-01", 1, 1)
	r.EndKind, r.EndCount, r.LastGenerated, r.GeneratedCount = rules.EndCount, 3, "2026-11-01", 1
	assertDates(t, rules.DueScheduledDates(r, "2027-06-01", nil), "2026-12-01", "2027-01-01")
	r.EndCount = 1
	assertDates(t, rules.DueScheduledDates(r, "2027-06-01", nil))
}

func TestGeneratingStartsAfterLastGenerated(t *testing.T) {
	t.Parallel()
	r := monthly("2026-11-01", 1, 1, 15)
	r.LastGenerated = "2026-12-01"
	assertDates(t, rules.DueScheduledDates(r, "2027-01-01", nil), "2026-12-15", "2027-01-01")
}

func TestResumingKeepsTheStepAnchoredAtTheStartDate(t *testing.T) {
	t.Parallel()
	r := weekly("2026-11-02", 2, 1)
	r.LastGenerated, r.GeneratedCount, r.ResumedFrom = "2026-11-02", 1, "2026-11-20"
	assertDates(t, rules.DueScheduledDates(r, "2026-12-31", nil), "2026-11-30", "2026-12-14", "2026-12-28")
}

func TestStoppedRuleHasNoDueDates(t *testing.T) {
	t.Parallel()
	r := monthly("2026-11-01", 1, 1)
	r.Stopped = true
	assertDates(t, rules.DueScheduledDates(r, "2027-06-01", nil))
	assertDates(t, rules.PreviewScheduledDates(r, "2026-11-01", 12, 3))
}

func TestDueDatesSkipDatesThatAlreadyHaveATransaction(t *testing.T) {
	t.Parallel()
	r := monthly("2026-11-01", 1, 1)
	assertDates(t, rules.DueScheduledDates(r, "2027-01-01", map[string]bool{"2026-12-01": true}), "2026-11-01", "2027-01-01")
}

func TestPreviewShowsAtMostTheGivenMonths(t *testing.T) {
	t.Parallel()
	got := rules.PreviewScheduledDates(monthly("2026-11-01", 1, 1), "2026-11-12", 12, 3)
	if len(got) != 12 || got[0] != "2026-12-01" || got[11] != "2027-11-01" {
		t.Errorf("預覽是 %v，要 2026-12-01 起 12 個月", got)
	}
}

func TestPreviewLooksAheadAtMostTheGivenYears(t *testing.T) {
	t.Parallel()
	assertDates(t, rules.PreviewScheduledDates(yearly("2026-01-01", 1, 1, 1), "2026-11-12", 12, 3), "2027-01-01", "2028-01-01", "2029-01-01")
}
