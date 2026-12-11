package cmd

import (
	"testing"

	"github.com/derethil/carbon/internal/workforce"
)

func TestFindLiveChoiceUsesCurrentBrowserID(t *testing.T) {
	choices := []workforce.EntryChoice{
		{Label: "Project (Customer A)", Value: "Project", ID: "live-a"},
		{Label: "Project (Customer B)", Value: "Project", ID: "live-b"},
	}
	selected := workforce.CachedChoice{Label: "Project (Customer B)", Value: "Project"}
	live, ok := findLiveChoice(choices, selected)
	if !ok || live.ID != "live-b" {
		t.Fatalf("expected the current ID for customer B, got %+v", live)
	}
	if _, ok := findLiveChoice(choices[:1], selected); ok {
		t.Fatal("matched a different customer's project to the cached selection")
	}
}

func TestEntryDefaultIndex(t *testing.T) {
	choices := []workforce.CachedChoice{
		{Label: "Project (Customer A)", Value: "Project"},
		{Label: "Project (Customer B)", Value: "Project"},
		{Label: "Direct Labor", Value: "Direct Labor"},
	}
	for _, tc := range []struct {
		preset string
		want   int
	}{
		{"Project (Customer B)", 1},
		{"direct labor", 2},
		{"Project", -1},
		{"overhead", -1},
		{"", -1},
	} {
		if got := entryDefaultIndex(choices, tc.preset); got != tc.want {
			t.Errorf("default %q selected %d, want %d", tc.preset, got, tc.want)
		}
	}
	if got := entryDefaultIndex(choices[:1], "unknown"); got != -1 {
		t.Errorf("unavailable explicit default selected %d with only one choice", got)
	}
}

func TestEntryChoiceFromFlag(t *testing.T) {
	choices := []workforce.CachedChoice{
		{Label: "Project (Customer A)", Value: "Project"},
		{Label: "Project (Customer B)", Value: "Project"},
	}
	choice, err := entryChoiceFromFlag("customer", " Project (Customer B) ", choices)
	if err != nil || choice != choices[1] {
		t.Fatalf("got %+v, %v; want %+v", choice, err, choices[1])
	}
	for _, value := range []string{"Project", "unknown"} {
		if _, err := entryChoiceFromFlag("customer", value, choices); err == nil {
			t.Errorf("accepted %q as a customer", value)
		}
	}
	if _, err := entryChoiceFromFlag("customer", " ", choices[:1]); err == nil {
		t.Fatal("accepted a blank flag as the only customer")
	}
}
