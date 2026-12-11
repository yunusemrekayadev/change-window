package schedule

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestWallTimeConvertsZonesAndRejectsDSTTransitions(t *testing.T) {
	cases := []struct{ value, zone, want string }{
		{"2026-12-12T16:00", "Europe/Istanbul", "2026-12-12T13:00:00Z"},
		{"2026-12-12T08:00", "America/New_York", "2026-12-12T13:00:00Z"},
		{"2026-03-08T02:30", "America/New_York", ""},
		{"2026-11-01T01:30", "America/New_York", ""},
		{"2026-02-30T01:00", "UTC", ""},
		{"2026-01-01T12:00", "Invalid/Zone", ""},
	}
	for _, c := range cases {
		t.Run(c.zone+c.value, func(t *testing.T) {
			got, err := ParseWall(c.value, c.zone)
			if c.want == "" {
				if !errors.Is(err, ErrDate) {
					t.Fatalf("expected invalid date, got %v", err)
				}
			} else if err != nil || got.Format(time.RFC3339) != c.want {
				t.Fatalf("got %s, %v", got, err)
			}
		})
	}
}

func TestWindowFormValidationAndFilters(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	form := url.Values{
		"key": {NewKey()}, "service": {"1"}, "title": {"   Test service   "}, "impact": {"high"},
		"reason": {"Schedule live maintenance."}, "rollback": {"Restore old buffers."}, "zone": {"UTC"},
		"start": {"2026-12-13T14:00"}, "end": {"2026-12-13T15:00"},
	}
	input, err := ParseInput(form, now)
	if err != nil || input.Title != "Test service" || input.End.Sub(input.Start) != time.Hour {
		t.Fatalf("%+v %v", input, err)
	}
	form.Set("end", "2026-12-15T15:00")
	if _, err = ParseInput(form, now); !errors.Is(err, ErrDate) {
		t.Fatalf("long range: %v", err)
	}
	form.Set("impact", "bad")
	if _, err = ParseInput(form, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid impact: %v", err)
	}
	filters := ParseFilters(url.Values{"state": {"approved"}, "service": {"4"}, "q": {strings.Repeat("ş", 90)}})
	if filters.State != "approved" || filters.Service != 4 || len([]rune(filters.Query)) != 80 {
		t.Fatalf("%+v", filters)
	}
	if got := ParseFilters(url.Values{"state": {"invalid"}, "service": {"-3"}, "q": {"oops\x00"}}); got != (Filters{}) {
		t.Fatal(got)
	}
}
