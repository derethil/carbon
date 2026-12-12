package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/derethil/carbon/internal/costpoint"
)

func TestReviewFriday(t *testing.T) {
	thursday := time.Date(2026, time.December, 10, 18, 0, 0, 0, time.Local)
	friday := time.Date(2026, time.December, 11, 0, 0, 0, 0, time.Local)
	dates := []time.Time{friday.AddDate(0, 0, -1), friday}
	if date := reviewFriday(thursday, dates); !date.Equal(friday) {
		t.Fatalf("review offered %s on Thursday; want %s", date, friday)
	}
	if date := reviewFriday(friday.Add(9*time.Hour), dates); !date.Equal(friday) {
		t.Fatalf("review offered %s on Friday; want %s", date, friday)
	}
	if date := reviewFriday(friday.AddDate(0, 0, 1), dates); !date.IsZero() {
		t.Fatalf("review offered a past Friday: %s", date)
	}
}

func TestPrintCostpointHoursShowsSigningStatusAtBottom(t *testing.T) {
	friday := time.Date(2026, time.December, 11, 0, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		status, footer string
	}{
		{status: "Open", footer: "Signed: No (Open)"},
		{status: "Signed", footer: "Signed: Yes"},
		{status: "Processed", footer: "Signed: Yes (Processed)"},
	} {
		var output strings.Builder
		sheet := costpoint.Timesheet{
			Status: tc.status,
			Dates:  []time.Time{friday},
			Lines:  []costpoint.TimesheetLine{{ChargeLine: costpoint.ChargeLine{Project: "Project A"}, Hours: []string{"8.00"}}},
		}
		if err := printCostpointHours(&output, sheet); err != nil {
			t.Fatal(err)
		}
		want := "\nCostpoint\n  Project A\n    Fri 2026-12-11  8.00\n\n" + tc.footer + "\n"
		if output.String() != want {
			t.Errorf("status %s rendered %q; want %q", tc.status, output.String(), want)
		}
	}
}
