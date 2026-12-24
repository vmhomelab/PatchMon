package notifications

import (
	"errors"
	"regexp"
	"time"
)

// patchCronPattern accepts a fixed time of day, every day, on given weekdays or on a day of
// the month that every month has. Anything more frequent makes no sense for patching.
var patchCronPattern = regexp.MustCompile(`^[0-5]?[0-9] ([01]?[0-9]|2[0-3]) (\* \* (\*|[0-6](,[0-6])*)|([1-9]|1[0-9]|2[0-8]) \* \*)$`)

// ValidatePatchCron checks the cron expression of a patch schedule.
func ValidatePatchCron(expr string) error {
	if !patchCronPattern.MatchString(expr) {
		return errors.New("choose a time of day and either weekdays or a day of the month from 1 to 28")
	}
	return nil
}

// NextPatchRun returns when a patch schedule runs next after from. It works on the wall clock,
// so that a schedule runs exactly once on the days the clocks change.
func NextPatchRun(expr, tz string, from time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	local := from.In(loc)
	wall := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), 0, time.UTC)
	for {
		if wall, err = NextCronRun(expr, "UTC", wall); err != nil {
			return time.Time{}, err
		}
		if wall.IsZero() {
			return time.Time{}, errors.New("the schedule never runs")
		}
		next := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, loc)
		if next.After(from) {
			return next, nil
		}
	}
}
