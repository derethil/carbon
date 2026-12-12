package workforce

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const optionsMaxAge = 7 * 24 * time.Hour

type OptionCache struct {
	path string
	data optionCacheData
}

type optionCacheData struct {
	Employer string                     `json:"employer"`
	Options  map[string]employerOptions `json:"options"`
}

type employerOptions struct {
	Customers    OptionList            `json:"customers"`
	Services     map[string]OptionList `json:"services,omitempty"`
	LastCustomer *savedCustomer        `json:"last_customer,omitempty"`
}

type savedCustomer struct {
	Choice CachedChoice `json:"choice"`
	Saved  time.Time    `json:"saved"`
}

type OptionList struct {
	Refreshed time.Time      `json:"refreshed"`
	Choices   []CachedChoice `json:"choices"`
}

// CachedChoice keeps labels and values independent of the current browser DOM.
type CachedChoice struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func ReadOptionCache(dir, profile string) (*OptionCache, error) {
	path, err := filepath.Abs(profile)
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, "workforce-options", fmt.Sprintf("%x.json", sha256.Sum256([]byte(path))))
	cache := &OptionCache{path: file, data: optionCacheData{Options: make(map[string]employerOptions)}}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return cache, nil
	}
	if err != nil {
		return cache, fmt.Errorf("read Workforce option cache: %w", err)
	}
	if err := json.Unmarshal(data, &cache.data); err != nil {
		return &OptionCache{path: file, data: optionCacheData{Options: make(map[string]employerOptions)}}, fmt.Errorf("read Workforce option cache: %w", err)
	}
	if cache.data.Options == nil {
		cache.data.Options = make(map[string]employerOptions)
	}
	return cache, nil
}

func (c *OptionCache) LastEmployer() string {
	return c.data.Employer
}

func (c *OptionCache) Customers(employer string) OptionList {
	return c.data.Options[employer].Customers
}

func (c *OptionCache) Services(employer string, customer CachedChoice) OptionList {
	return c.data.Options[employer].Services[customer.cacheKey()]
}

func (c *OptionCache) LastCustomer(employer string) CachedChoice {
	if last := c.data.Options[employer].LastCustomer; last != nil {
		return last.Choice
	}
	return CachedChoice{}
}

func (c *OptionCache) RecordLastCustomer(employer string, customer CachedChoice, now time.Time) {
	options := c.data.Options[employer]
	options.LastCustomer = &savedCustomer{Choice: customer, Saved: now}
	c.data.Options[employer] = options
}

func (c *OptionCache) RecordCustomers(employer string, choices []EntryChoice, now time.Time) {
	c.data.Employer = employer
	options := c.data.Options[employer]
	options.Customers = cacheOptions(choices, now)
	c.data.Options[employer] = options
}

func (c *OptionCache) RecordServices(employer string, customer CachedChoice, choices []EntryChoice, now time.Time) {
	options := c.data.Options[employer]
	if options.Services == nil {
		options.Services = make(map[string]OptionList)
	}
	options.Services[customer.cacheKey()] = cacheOptions(choices, now)
	c.data.Options[employer] = options
}

func (c *OptionCache) Save() error {
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Another invocation may have refreshed a different list while this one
	// was accepting terminal input. Keep the newest lists and saved customers.
	if data, err := os.ReadFile(c.path); err == nil {
		var previous optionCacheData
		if json.Unmarshal(data, &previous) == nil {
			c.keepNewerOptions(previous.Options)
		}
	}
	file, err := os.CreateTemp(dir, ".workforce-options-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	writeErr := json.NewEncoder(file).Encode(c.data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), c.path)
}

func (c *OptionCache) keepNewerOptions(previous map[string]employerOptions) {
	for employer, prior := range previous {
		current, ok := c.data.Options[employer]
		if !ok {
			c.data.Options[employer] = prior
			continue
		}
		if prior.Customers.Refreshed.After(current.Customers.Refreshed) {
			current.Customers = prior.Customers
		}
		if last := prior.LastCustomer; last != nil && (current.LastCustomer == nil || last.Saved.After(current.LastCustomer.Saved)) {
			current.LastCustomer = last
		}
		if current.Services == nil {
			current.Services = make(map[string]OptionList, len(prior.Services))
		}
		for customer, list := range prior.Services {
			if list.Refreshed.After(current.Services[customer].Refreshed) {
				current.Services[customer] = list
			}
		}
		c.data.Options[employer] = current
	}
}

func (l OptionList) Stale(now time.Time) bool {
	return len(l.Choices) == 0 || now.Sub(l.Refreshed) >= optionsMaxAge || l.Refreshed.After(now)
}

func CacheChoice(choice EntryChoice) CachedChoice {
	return CachedChoice{Label: choice.Label, Value: choice.Value}
}

func cacheOptions(choices []EntryChoice, now time.Time) OptionList {
	cached := make([]CachedChoice, len(choices))
	for i, choice := range choices {
		cached[i] = CacheChoice(choice)
	}
	return OptionList{Refreshed: now, Choices: cached}
}

func (c CachedChoice) cacheKey() string {
	return strconv.Quote(c.Label) + strconv.Quote(c.Value)
}
