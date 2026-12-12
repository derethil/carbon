package workforce

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOptionCacheScopesChoicesAndDropsDOMIDs(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "chromium")
	cache, err := ReadOptionCache(dir, profile)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	first := EntryChoice{ID: "volatile-customer-id", Label: "Customer (Project A)", Value: "Customer"}
	second := EntryChoice{ID: "another-volatile-id", Label: "Customer (Project B)", Value: "Customer"}
	service := EntryChoice{ID: "volatile-service-id", Label: "Direct Labor", Value: "Direct Labor"}
	cache.RecordCustomers("employer-a", []EntryChoice{first, second}, now)
	cache.RecordServices("employer-a", CacheChoice(first), []EntryChoice{service}, now)
	cache.RecordCustomers("employer-b", []EntryChoice{first}, now)
	if err := cache.Save(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(cache.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("volatile")) {
		t.Fatal("cache stored a browser option ID")
	}
	reopened, err := ReadOptionCache(dir, profile)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.LastEmployer() != "employer-b" || len(reopened.Services("employer-b", CacheChoice(first)).Choices) != 0 {
		t.Fatal("the other employer inherited a service list")
	}
	if len(reopened.Services("employer-a", CacheChoice(first)).Choices) != 1 || len(reopened.Services("employer-a", CacheChoice(second)).Choices) != 0 {
		t.Fatal("services were not scoped to the selected customer and project")
	}
}

func TestOptionCacheKeepsLatestSavedCustomer(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "chromium")
	current, err := ReadOptionCache(dir, profile)
	if err != nil {
		t.Fatal(err)
	}
	older, err := ReadOptionCache(dir, profile)
	if err != nil {
		t.Fatal(err)
	}
	first := CachedChoice{Label: "Customer (Project A)", Value: "Customer"}
	second := CachedChoice{Label: "Customer (Project B)", Value: "Customer"}
	now := time.Now()
	older.RecordLastCustomer("employer-a", first, now.Add(-time.Minute))
	current.RecordLastCustomer("employer-a", second, now)
	if err := current.Save(); err != nil {
		t.Fatal(err)
	}
	if err := older.Save(); err != nil {
		t.Fatal(err)
	}

	reopened, err := ReadOptionCache(dir, profile)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.LastCustomer("employer-a"); got != second {
		t.Fatalf("last customer = %+v, want %+v", got, second)
	}
	if got := reopened.LastCustomer("employer-b"); got != (CachedChoice{}) {
		t.Fatalf("a different employer inherited the last customer: %+v", got)
	}
}

func TestOptionListStaleness(t *testing.T) {
	now := time.Now()
	options := OptionList{Refreshed: now, Choices: []CachedChoice{{Value: "Direct Labor"}}}
	if options.Stale(now) || !options.Stale(now.Add(optionsMaxAge)) || !options.Stale(now.Add(-time.Second)) {
		t.Fatal("freshness was not bounded by the refresh timestamp")
	}
}
