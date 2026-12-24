package notifications

import (
	"testing"
	"time"
)

func TestValidatePatchCron(t *testing.T) {
	for expr, ok := range map[string]bool{
		"0 3 * * *": true, "30 23 * * 0,6": true, "5 04 28 * *": true, "59 0 1 * *": true,
		"* 3 * * *": false, "0 * * * *": false, "*/5 3 * * *": false, "0 24 * * *": false, "60 3 * * *": false,
		"0 3 31 * *": false, "0 3 1 * 1": false, "0 3 * * 7": false, "0 3 * 2 *": false, "@hourly": false, "": false,
	} {
		if err := ValidatePatchCron(expr); (err == nil) != ok {
			t.Errorf("%q: %v", expr, err)
		}
		if ok {
			if _, err := NextPatchRun(expr, "Europe/Berlin", time.Now()); err != nil {
				t.Errorf("%q cannot be scheduled: %v", expr, err)
			}
		}
	}
}

func TestPatchCronAcrossClockChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// Sunday 28 March 2027 has no 02:30 in Berlin, so it runs at 03:30.
	for expr, want := range map[string]string{"0 3 * * 0": "2027-03-28 03:00", "30 2 * * 0": "2027-03-28 03:30"} {
		next, err := NextPatchRun(expr, "Europe/Berlin", time.Date(2027, 3, 27, 12, 0, 0, 0, berlin))
		if err != nil || next.Format("2006-01-02 15:04") != want {
			t.Errorf("%s = %s, %v, want %s", expr, next, err, want)
		}
	}
	// 02:30 happens twice on Sunday 31 October 2027.
	first, _ := NextPatchRun("30 2 * * 0", "Europe/Berlin", time.Date(2027, 10, 30, 12, 0, 0, 0, berlin))
	second, _ := NextPatchRun("30 2 * * 0", "Europe/Berlin", first)
	if second.Sub(first) < 24*time.Hour {
		t.Errorf("starts twice in one night: %s and %s", first, second)
	}
}
