package workforce

import (
	"testing"
	"time"
)

func TestVerifyEntryValues(t *testing.T) {
	expected := EntryValues{
		Date:     time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
		Minutes:  450,
		Customer: "Customer A",
		Service:  "Direct Labor",
		Notes:    "Example notes",
	}
	raw := rawEntryValues{
		Date:     "12/01/2026",
		Duration: "07:30",
		Customer: expected.Customer,
		Service:  expected.Service,
		Notes:    expected.Notes,
	}
	values, err := verifyEntryValues(raw, expected)
	if err != nil || values != expected {
		t.Fatalf("readback returned %+v, %v; want %+v", values, err, expected)
	}

	raw.Duration = "07:31"
	if _, err := verifyEntryValues(raw, expected); err == nil {
		t.Fatal("readback accepted a duration different from the intended entry")
	}
}
