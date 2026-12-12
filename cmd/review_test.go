package cmd

import (
	"testing"
	"time"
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
