package main

import (
	"slices"
	"testing"
	"time"
)

func TestNewestFirst(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC) }
	tags := map[string]time.Time{"1.0": day(1), "1.0.0": day(5), "v1.1": day(3), "1.1": day(3), "0.9": {}}
	want := []string{"1.0.0", "1.1", "v1.1", "1.0", "0.9"}
	for range 50 {
		if got := newestFirst(tags); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestLatestTarget(t *testing.T) {
	published := map[string]struct{}{"4.4.0-beta.3": {}, "4.4.4": {}, "4.5.0": {}, "1.0.0+2": {}}
	for _, tt := range []struct {
		stable, prior, current, want string
	}{
		{"4.4.4", "4.4.4", "4.4.0-beta.3", "4.4.4"},
		{"4.4.4", "", "4.5.0", "4.4.4"},
		{"4.4.4", "", "", "4.4.4"},
		{"4.4.4", "4.4.4", "4.4.4", "4.4.4"},
		{"4.4.5", "4.4.4", "4.4.0-beta.3", "4.4.4"},
		{"4.4.5", "4.4.4", "4.5.0", "4.5.0"},
		{"4.4.5", "4.4.4", "4.4.4", "4.4.4"},
		{"4.4.5", "", "4.4.0-beta.3", "4.4.0-beta.3"},
		{"4.4.5", "1.0.0+2", "1.0.0", "1.0.0+2"},
		{"", "4.4.4", "4.4.0-beta.3", "4.4.4"},
		{"", "", "", ""},
	} {
		if got := latestTarget(tt.stable, tt.prior, tt.current, published); got != tt.want {
			t.Errorf("latestTarget(%q, %q, %q) = %q, want %q", tt.stable, tt.prior, tt.current, got, tt.want)
		}
	}
}
