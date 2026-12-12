package costpoint

import (
	"testing"
	"time"
)

func TestMatchesReviewedHours(t *testing.T) {
	date := time.Date(2026, time.December, 11, 0, 0, 0, 0, time.Local)
	charge := ChargeLine{Project: "Project A", Location: "LOC-1"}
	reviewed := Timesheet{
		Dates: []time.Time{date.AddDate(0, 0, -1), date},
		Lines: []TimesheetLine{{ChargeLine: charge, Hours: []string{"", "8.00"}}},
	}
	saved := Timesheet{
		Dates: reviewed.Dates,
		Lines: []TimesheetLine{{ChargeLine: charge, Hours: []string{"0.00", "8"}}},
	}
	if !matchesReviewedHours(reviewed, saved) {
		t.Fatal("equivalent hours should match")
	}
	saved.Lines[0].Hours[0] = "0.50"
	if matchesReviewedHours(reviewed, saved) {
		t.Fatal("changed hours should fail verification")
	}
	saved.Lines[0].Hours[0] = "0.00"
	saved.Lines[0].Location = "LOC-2"
	if matchesReviewedHours(reviewed, saved) {
		t.Fatal("changed charge lines should fail verification")
	}
}
