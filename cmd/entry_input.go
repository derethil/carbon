package cmd

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/derethil/carbon/internal/cliutil"
	"github.com/urfave/cli/v3"
)

func readEntryValue[T any](ctx context.Context, cmd *cli.Command, flag, question, preset string, parse func(string) (T, error)) (T, error) {
	if cmd.IsSet(flag) {
		value, err := parse(strings.TrimSpace(cmd.String(flag)))
		if err != nil {
			return value, fmt.Errorf("--%s: %w", flag, err)
		}
		return value, nil
	}

	input, err := cliutil.PromptForValue(ctx, question, preset, func(value string) error {
		_, err := parse(value)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return parse(input)
}

func parseEntryNote(input string) (string, error) {
	if input == "" {
		return "", errors.New("enter a note")
	}
	return input, nil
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
