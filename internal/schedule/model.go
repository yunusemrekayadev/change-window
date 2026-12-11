package schedule

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

type User struct{ Name, Role string }

func (u User) Approver() bool { return u.Role == "approver" }

type Service struct {
	ID            int16
	Name, Turkish string
}

func (s Service) Label(language string) string {
	if language == "tr" {
		return s.Turkish
	}
	return s.Name
}

type Change struct {
	ID                                                               int64
	Service                                                          Service
	Title, TitleTR, Impact, Reason, Rollback, Zone, State, Requester string
	Start, End                                                       time.Time
	Conflicts                                                        int
}

func (c Change) Label(language string) string {
	if language == "tr" && c.TitleTR != "" {
		return c.TitleTR
	}
	return c.Title
}
func (c Change) Ref() string { return fmt.Sprintf("CW-%04d", c.ID) }
func (c Change) CanCancel(user User) bool {
	return (c.State == "pending" && c.Requester == user.Name) ||
		((c.State == "pending" || c.State == "approved") && user.Approver())
}

type Event struct {
	Action, Actor, Note string
	At                  time.Time
}

type Input struct {
	Key                                            string
	ServiceID                                      int16
	Title, TitleTR, Impact, Reason, Rollback, Zone string
	Start, End                                     time.Time
}

type Filters struct {
	State, Query string
	Service      int16
}

type Metrics struct{ Approved, Pending, Conflicts, Services int }

var (
	ErrInvalid     = errors.New("invalid")
	ErrDate        = errors.New("date_invalid")
	ErrMissing     = errors.New("not_found")
	ErrForbidden   = errors.New("forbidden")
	ErrConflict    = errors.New("conflict")
	ErrStale       = errors.New("stale")
	ErrLogin       = errors.New("login_invalid")
	ErrUnavailable = errors.New("unavailable")
)

var Zones = []string{"Europe/Istanbul", "UTC", "Europe/London", "America/New_York", "Asia/Tokyo"}
var States = []string{"pending", "approved", "declined", "cancelled"}
var Impacts = []string{"low", "medium", "high"}

var requestKey = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func ParseInput(form url.Values, now time.Time) (Input, error) {
	service, err := strconv.ParseInt(form.Get("service"), 10, 16)
	item := Input{
		Key: form.Get("key"), ServiceID: int16(service), Title: strings.TrimSpace(form.Get("title")),
		Impact: form.Get("impact"), Reason: strings.TrimSpace(form.Get("reason")),
		Rollback: strings.TrimSpace(form.Get("rollback")), Zone: form.Get("zone"),
	}
	if err != nil || service < 1 || !requestKey.MatchString(item.Key) || !contains(Impacts, item.Impact) ||
		!validText(item.Title, 3, 120) || !validText(item.Reason, 8, 1200) || !validText(item.Rollback, 8, 1200) {
		return Input{}, ErrInvalid
	}
	item.Start, err = ParseWall(form.Get("start"), item.Zone)
	if err != nil {
		return Input{}, err
	}
	item.End, err = ParseWall(form.Get("end"), item.Zone)
	if err != nil || !item.Start.After(now) || !item.End.After(item.Start) || item.End.Sub(item.Start) > 24*time.Hour {
		return Input{}, ErrDate
	}
	return item, nil
}

// ParseWall round-trips each nearby UTC offset to reject skipped and ambiguous wall clock times.
func ParseWall(value, zone string) (time.Time, error) {
	if !contains(Zones, zone) {
		return time.Time{}, ErrDate
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, ErrDate
	}
	const layout = "2006-01-02T15:04"
	wall, err := time.Parse(layout, value)
	if err != nil || wall.Year() < 2000 || wall.Year() > 2200 {
		return time.Time{}, ErrDate
	}
	offsets := make(map[int]bool)
	for _, delta := range []time.Duration{-36 * time.Hour, 0, 36 * time.Hour} {
		_, offset := wall.Add(delta).In(location).Zone()
		offsets[offset] = true
	}
	var found time.Time
	for offset := range offsets {
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		if candidate.In(location).Format(layout) != value {
			continue
		}
		if !found.IsZero() {
			return time.Time{}, ErrDate
		}
		found = candidate.UTC()
	}
	if found.IsZero() {
		return time.Time{}, ErrDate
	}
	return found, nil
}

func ParseFilters(form url.Values) Filters {
	var f Filters
	if state := form.Get("state"); contains(States, state) {
		f.State = state
	}
	if service, err := strconv.ParseInt(form.Get("service"), 10, 16); err == nil && service > 0 {
		f.Service = int16(service)
	}
	q := []rune(strings.TrimSpace(form.Get("q")))
	if len(q) > 80 {
		q = q[:80]
	}
	f.Query = string(q)
	if strings.ContainsRune(f.Query, 0) {
		f.Query = ""
	}
	return f
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
func validText(value string, min, max int) bool {
	length := len([]rune(value))
	return length >= min && length <= max && !strings.ContainsRune(value, 0)
}
