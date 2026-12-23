package steps

import (
	"context"

	"go.laravel.com/date"

	"app/models"
)

// DayTotal is one day's summed steps over its hourly buckets.
// DistanceM is nil when no bucket that day recorded a
// distance, so "no distance data" never reads as zero metres.
type DayTotal struct {
	Date      date.Date
	Steps     int64
	DistanceM *float64
}

// HourTotal is one hour's bucket inside a day, or the zero
// hour when the day has no bucket for it.
type HourTotal struct {
	Hour      int64
	Steps     int64
	DistanceM *float64
}

// WeekTotal is one ISO week's summed steps (Monday start),
// counting only buckets inside the queried range.
type WeekTotal struct {
	WeekStart date.Date
	Steps     int64
	DistanceM *float64
}

// Summary is the derived step read behind GET /api/steps/summary
// and the web dashboard: one day's hour-by-hour view, daily
// totals for every day in [From, To] (zero-filled where a day
// has no buckets), and the ISO weeks overlapping the range.
type Summary struct {
	From       date.Date
	To         date.Date
	On         date.Date
	Hourly     []HourTotal
	Daily      []DayTotal
	Weekly     []WeekTotal
	TodaySteps int64
}

// WindowStats is the MCP-facing step context for a window:
// only the days that have buckets, plus their total and the
// average over those recorded days. Context only — the
// training load model never reads it.
type WindowStats struct {
	Daily             []DayTotal
	TotalSteps        int64
	AverageDailySteps *float64
	DaysWithData      int64
}

// liveBucketsInRange loads the live (not soft-deleted) buckets
// whose date falls in [from, to] inclusive, oldest first.
func (s *Service) liveBucketsInRange(ctx context.Context, from, to date.Date) ([]models.StepBucket, error) {
	rows, err := models.Query[models.StepBucket]().
		WhereGe("date", from).
		WhereLe("date", to).
		OrderBy("date").
		OrderBy("hour").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.StepBucket{}
	}

	return rows, nil
}

// Summary derives the dashboard read for [from, to] with the
// hour-by-hour view of `on`. Daily entries cover every day in
// the range (zero steps where nothing was recorded) so charts
// get a continuous axis; hourly always holds all 24 hours.
func (s *Service) Summary(ctx context.Context, from, to, on date.Date) (Summary, error) {
	buckets, err := s.liveBucketsInRange(ctx, from, to)
	if err != nil {
		return Summary{}, err
	}

	hourly := make([]HourTotal, 24)
	for h := range hourly {
		hourly[h].Hour = int64(h)
	}
	// The hourly day may sit outside [from, to] when a caller
	// asks for a different day than the trend range; load it
	// on its own in that case.
	hourlyBuckets := buckets
	if on.Before(from) || on.After(to) {
		hourlyBuckets, err = s.liveBucketsInRange(ctx, on, on)
		if err != nil {
			return Summary{}, err
		}
	}
	var todaySteps int64
	for _, b := range hourlyBuckets {
		if b.Date == on && b.Hour >= 0 && b.Hour < 24 {
			hourly[b.Hour].Steps = b.Steps
			hourly[b.Hour].DistanceM = b.DistanceM
			todaySteps += b.Steps
		}
	}

	byDay := map[date.Date]*DayTotal{}
	for _, b := range buckets {
		day, ok := byDay[b.Date]
		if !ok {
			day = &DayTotal{Date: b.Date}
			byDay[b.Date] = day
		}
		day.Steps += b.Steps
		day.DistanceM = addDistance(day.DistanceM, b.DistanceM)
	}

	daily := make([]DayTotal, 0, int(from.DaysUntil(to))+1)
	for d := from; !d.After(to); d = d.AddDays(1) {
		if day, ok := byDay[d]; ok {
			daily = append(daily, *day)
		} else {
			daily = append(daily, DayTotal{Date: d})
		}
	}

	weekStarts := map[date.Date]*WeekTotal{}
	var weekOrder []date.Date
	for d := mondayOf(from); !d.After(to); d = d.AddDays(7) {
		weekStarts[d] = &WeekTotal{WeekStart: d}
		weekOrder = append(weekOrder, d)
	}
	for _, b := range buckets {
		week := weekStarts[mondayOf(b.Date)]
		if week == nil {
			continue
		}
		week.Steps += b.Steps
		week.DistanceM = addDistance(week.DistanceM, b.DistanceM)
	}
	weekly := make([]WeekTotal, 0, len(weekOrder))
	for _, start := range weekOrder {
		weekly = append(weekly, *weekStarts[start])
	}

	return Summary{
		From:       from,
		To:         to,
		On:         on,
		Hourly:     hourly,
		Daily:      daily,
		Weekly:     weekly,
		TodaySteps: todaySteps,
	}, nil
}

// WindowStats summarizes recorded step days inside [from, to]
// for MCP context: days without buckets are absent (not zero),
// so the average is over days that actually recorded steps.
func (s *Service) WindowStats(ctx context.Context, from, to date.Date) (WindowStats, error) {
	buckets, err := s.liveBucketsInRange(ctx, from, to)
	if err != nil {
		return WindowStats{}, err
	}
	byDay := map[date.Date]*DayTotal{}
	var order []date.Date
	var total int64
	for _, b := range buckets {
		day, ok := byDay[b.Date]
		if !ok {
			day = &DayTotal{Date: b.Date}
			byDay[b.Date] = day
			order = append(order, b.Date)
		}
		day.Steps += b.Steps
		day.DistanceM = addDistance(day.DistanceM, b.DistanceM)
		total += b.Steps
	}

	stats := WindowStats{
		TotalSteps:   total,
		DaysWithData: int64(len(order)),
	}
	for _, d := range order {
		stats.Daily = append(stats.Daily, *byDay[d])
	}
	if len(order) > 0 {
		average := float64(total) / float64(len(order))
		stats.AverageDailySteps = &average
	}
	if stats.Daily == nil {
		stats.Daily = []DayTotal{}
	}

	return stats, nil
}

// mondayOf returns the Monday of the ISO week holding d.
func mondayOf(d date.Date) date.Date {
	return d.AddDays(-((int(d.Weekday()) + 6) % 7))
}

// addDistance sums a bucket distance into a running total,
// keeping nil until some bucket actually recorded a distance.
func addDistance(total, next *float64) *float64 {
	if next == nil {
		return total
	}
	if total == nil {
		v := *next

		return &v
	}
	*total += *next

	return total
}
