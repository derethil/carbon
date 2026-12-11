package cmd

import "testing"

func TestParseEntryMinutes(t *testing.T) {
	for _, test := range []struct {
		input string
		want  int
	}{
		{"8", 480},
		{"7.5", 450},
		{"7:30", 450},
		{"0:01", 1},
		{"24:00", 1440},
		{"0", 0},
		{"7:60", 0},
		{"7:+5", 0},
		{"24:01", 0},
		{"0.01", 0},
	} {
		t.Run(test.input, func(t *testing.T) {
			got, err := parseEntryMinutes(test.input)
			if got != test.want || (err == nil) != (test.want > 0) {
				t.Fatalf("got %d, %v; want %d minutes", got, err, test.want)
			}
		})
	}
}
