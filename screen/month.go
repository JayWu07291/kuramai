package screen

import (
	"fmt"
	"time"
)

const monthLayout = "2006-01"

func MonthOf(date string) string { return date[:len(monthLayout)] }

func ShiftMonth(month string, delta int) string {
	t, err := time.Parse(monthLayout, month)
	if err != nil {
		return month
	}
	return t.AddDate(0, delta, 0).Format(monthLayout)
}

func MonthLabel(month string) string {
	t, err := time.Parse(monthLayout, month)
	if err != nil {
		return month
	}
	return fmt.Sprintf("%d 年 %d 月", t.Year(), int(t.Month()))
}

var weekdays = [...]string{"日", "一", "二", "三", "四", "五", "六"}

func dayLabel(date string) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%d/%d 星期%s", int(t.Month()), t.Day(), weekdays[t.Weekday()])
}
