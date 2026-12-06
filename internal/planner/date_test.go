package planner

import (
	"testing"
	"time"
)

func TestNormalizeDateInput(t *testing.T) {
	// Base Sunday: 2026-11-08 (weekday = time.Sunday)
	baseSunday, err := time.Parse("2006-01-02", "2026-11-08")
	if err != nil {
		t.Fatalf("failed to parse base date: %v", err)
	}

	tests := []struct {
		input    string
		expected string
	}{
		{"", "2026-11-08"},
		{"2026-11-09", "2026-11-09"},
		{"today", "2026-11-08"},
		{"tonight", "2026-11-08"},
		{"tomorrow", "2026-11-09"},
		{"tmrw", "2026-11-09"},
		{"yesterday", "2026-11-07"},
		{"Monday", "2026-11-09"},
		{"mon", "2026-11-09"},
		{"Tuesday", "2026-11-10"},
		{"tue", "2026-11-10"},
		{"Wednesday", "2026-11-11"},
		{"wed", "2026-11-11"},
		{"Thursday", "2026-11-12"},
		{"thu", "2026-11-12"},
		{"Friday", "2026-11-13"},
		{"fri", "2026-11-13"},
		{"Saturday", "2026-11-14"},
		{"sat", "2026-11-14"},
		{"Sunday", "2026-11-08"},
		{"next Sunday", "2026-11-15"},
	}

	for _, tc := range tests {
		actual := NormalizeDateInput(tc.input, baseSunday)
		if actual != tc.expected {
			t.Errorf("NormalizeDateInput(%q, baseSunday) = %q; want %q", tc.input, actual, tc.expected)
		}
	}
}

func TestNormalizeDateInputOnWednesday(t *testing.T) {
	// Base Wednesday: 2026-11-11
	baseWed, _ := time.Parse("2006-01-02", "2026-11-11")

	tests := []struct {
		input    string
		expected string
	}{
		{"Wednesday", "2026-11-11"},
		{"Thursday", "2026-11-12"},
		{"Friday", "2026-11-13"},
		{"Saturday", "2026-11-14"},
		{"Sunday", "2026-11-15"},
		{"Monday", "2026-11-16"},
		{"Tuesday", "2026-11-17"},
	}

	for _, tc := range tests {
		actual := NormalizeDateInput(tc.input, baseWed)
		if actual != tc.expected {
			t.Errorf("NormalizeDateInput(%q, baseWed) = %q; want %q", tc.input, actual, tc.expected)
		}
	}
}
