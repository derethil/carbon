package cmd

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/urfave/cli/v3"
)

func entryInput[T any](cmd *cli.Command, flag, title string, value *string, goingBack *bool, parse func(string) (T, error)) (huh.Field, error) {
	validate := func(input string) error {
		_, err := parse(strings.TrimSpace(input))
		return err
	}
	if cmd.IsSet(flag) {
		*value = cmd.String(flag)
		if err := validate(*value); err != nil {
			return nil, fmt.Errorf("--%s: %w", flag, err)
		}
		return nil, nil
	}
	return huh.NewInput().Key(flag).Title(title).Value(value).Validate(validateEntryField(goingBack, validate)), nil
}

func entryNoteInput(cmd *cli.Command, note *string, goingBack *bool, optional bool) (huh.Field, error) {
	validate := func(input string) error {
		if !optional && strings.TrimSpace(input) == "" {
			return errors.New("enter a note")
		}
		return nil
	}
	if cmd.IsSet("note") {
		*note = cmd.String("note")
		if err := validate(*note); err != nil {
			return nil, fmt.Errorf("--note: %w", err)
		}
		return nil, nil
	}
	return huh.NewText().Title("Notes").Lines(3).CharLimit(0).Value(note).Validate(validateEntryField(goingBack, validate)), nil
}

func validateEntryField[T any](goingBack *bool, validate func(T) error) func(T) error {
	return func(value T) error {
		if *goingBack {
			return nil
		}
		return validate(value)
	}
}

func parseEntryDate(input string) (time.Time, error) {
	date, err := time.ParseInLocation(time.DateOnly, input, time.Local)
	if err != nil {
		return time.Time{}, errors.New("enter a date as YYYY-MM-DD")
	}
	return date, nil
}

func parseEntryMinutes(input string) (int, error) {
	const minutesPerDay = 24 * 60
	if hour, minute, ok := strings.Cut(input, ":"); ok {
		if len(minute) != 2 || strings.Trim(hour+minute, "0123456789") != "" {
			return 0, errors.New("enter hours as a number or H:MM, such as 8 or 7:30")
		}
		hours, hourErr := strconv.Atoi(hour)
		minutes, minuteErr := strconv.Atoi(minute)
		if hourErr != nil || minuteErr != nil || hours > 24 || minutes >= 60 {
			return 0, errors.New("enter hours as a number or H:MM, such as 8 or 7:30")
		}
		total := hours*60 + minutes
		if total == 0 || total > minutesPerDay {
			return 0, errors.New("enter a duration greater than zero and at most 24 hours")
		}
		return total, nil
	}

	if strings.Trim(input, "0123456789.") != "" {
		return 0, errors.New("enter hours as a number or H:MM, such as 8 or 7:30")
	}
	hours, err := strconv.ParseFloat(input, 64)
	if err != nil || hours <= 0 || hours > 24 {
		return 0, errors.New("enter a duration greater than zero and at most 24 hours")
	}
	minutes := math.Round(hours * 60)
	if minutes < 1 || math.Abs(hours*60-minutes) > 1e-8 {
		return 0, errors.New("enter a whole-minute duration, such as 7.5 or 7:30")
	}
	return int(minutes), nil
}

func formatEntryMinutes(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}
