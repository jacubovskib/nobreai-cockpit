package scrum

import "time"

// SprintDates dá o início (data de now no fuso do time) e o fim (início + days - 1), em AAAA-MM-DD.
func SprintDates(now time.Time, loc *time.Location, days int) (start, end string) {
	d := now.In(loc)
	first := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	return first.Format("2006-01-02"), first.AddDate(0, 0, days-1).Format("2006-01-02")
}
