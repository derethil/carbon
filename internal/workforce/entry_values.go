package workforce

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

type EntryValues struct {
	Date     time.Time
	Minutes  int
	Customer string
	Service  string
	Notes    string
}

func (f *EntryForm) Fill(entry EntryValues) (EntryValues, error) {
	if err := f.setTime(entry.Date, entry.Minutes); err != nil {
		return EntryValues{}, err
	}
	if err := f.setNotes(entry.Notes); err != nil {
		return EntryValues{}, err
	}
	raw, err := f.readValues()
	if err != nil {
		return EntryValues{}, err
	}
	return verifyEntryValues(raw, entry)
}

func verifyEntryValues(raw rawEntryValues, expected EntryValues) (EntryValues, error) {
	date, err := time.ParseInLocation("1/2/2006", raw.Date, expected.Date.Location())
	if err != nil || !date.Equal(expected.Date) {
		return EntryValues{}, fmt.Errorf("Workforce kept date %q instead of %s", raw.Date, expected.Date.Format(time.DateOnly))
	}
	minutes, err := readDuration(raw.Duration)
	if err != nil || minutes != expected.Minutes {
		return EntryValues{}, fmt.Errorf("Workforce kept duration %q instead of %d:%02d", raw.Duration, expected.Minutes/60, expected.Minutes%60)
	}
	if raw.Customer != expected.Customer {
		return EntryValues{}, fmt.Errorf("Workforce kept customer %q instead of %q", raw.Customer, expected.Customer)
	}
	if raw.Service != expected.Service {
		return EntryValues{}, fmt.Errorf("Workforce kept service %q instead of %q", raw.Service, expected.Service)
	}
	if raw.Notes != expected.Notes {
		return EntryValues{}, errors.New("Workforce did not retain the notes as entered")
	}
	return EntryValues{Date: date, Minutes: minutes, Customer: raw.Customer, Service: raw.Service, Notes: raw.Notes}, nil
}

func readDuration(value string) (int, error) {
	hour, minute, ok := strings.Cut(value, ":")
	hours, hourErr := strconv.Atoi(hour)
	minutes, minuteErr := strconv.Atoi(minute)
	if !ok || hourErr != nil || minuteErr != nil || hours < 0 || hours > 24 || minutes < 0 || minutes >= 60 {
		return 0, errors.New("invalid Workforce duration")
	}
	total := hours*60 + minutes
	if total == 0 || total > 24*60 {
		return 0, errors.New("invalid Workforce duration")
	}
	return total, nil
}

type rawEntryValues struct {
	Date     string
	Duration string
	Customer string
	Service  string
	Notes    string
}

func (f *EntryForm) readValues() (rawEntryValues, error) {
	ctx, cancel := context.WithTimeout(f.tab, 8*time.Second)
	defer cancel()
	read := `(() => {
	  const value = selector => document.querySelector(selector)?.value ?? '';
	  return {
	    Date: value(` + strconv.Quote(dateField) + `),
	    Duration: value(` + strconv.Quote(durationField) + `),
	    Customer: value(` + strconv.Quote(customerField) + `),
	    Service: value(` + strconv.Quote(serviceField) + `),
	    Notes: value(` + strconv.Quote(notesField) + `)
	  };
	})()`
	values, err := chromedp.Run(ctx, chromedp.Evaluate[rawEntryValues](read))
	if err != nil {
		return rawEntryValues{}, fmt.Errorf("read the filled Workforce form: %w", err)
	}
	if values.Date == "" || values.Duration == "" || values.Customer == "" || values.Service == "" || values.Notes == "" {
		return rawEntryValues{}, errors.New("Workforce left one or more required fields empty")
	}
	return values, nil
}
