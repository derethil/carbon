package workforce

import "testing"

func TestTotalCustomerMinutesExcludesTimeOff(t *testing.T) {
	entries := []TimeEntry{
		{Date: "2026-12-07", Customer: "Project A", Hours: "03:30"},
		{Date: "2026-12-07", Customer: "Project A", Hours: "02:00", TimeOff: true},
		{Date: "2026-12-07", Customer: "Project B", Hours: "04:00"},
		{Date: "2026-12-08", Customer: "Project A", Hours: "06:00"},
	}
	minutes, err := totalCustomerMinutes(entries, "Project A", "2026-12-07")
	if err != nil || minutes != 210 {
		t.Fatalf("got %d minutes, %v; want 210 minutes", minutes, err)
	}
}
