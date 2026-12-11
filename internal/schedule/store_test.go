package schedule

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgreSQLWorkflow(t *testing.T) {
	if os.Getenv("CW_TEST_DB") != "1" {
		t.Skip("Run against PostgreSQL with the Compose verify service.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig("")
	if err != nil {
		t.Fatal(err)
	}
	database, err := pgxpool.NewWithConfig(ctx, config.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	schema := "cw_test_" + fmt.Sprint(time.Now().UnixNano())
	if _, err = database.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := database.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	store, err := Open(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Pool.Close()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	requester := User{"requester", "requester"}
	approver := User{"approver", "approver"}
	another := User{"other", "requester"}
	const password = "Fixture password 48"
	must(store.EnsureUser(ctx, requester, password))
	must(store.EnsureUser(ctx, approver, "Reviewer password 51"))
	must(store.EnsureUser(ctx, another, "Another password 55"))
	must(store.EnsureUser(ctx, requester, password))

	t.Run("authenticated sessions are hashed and revocable", func(t *testing.T) {
		if _, err := store.SignIn(ctx, "requester", "wrong password"); !errors.Is(err, ErrLogin) {
			t.Fatal(err)
		}
		if _, err := store.SignIn(ctx, "missing", "wrong password"); !errors.Is(err, ErrLogin) {
			t.Fatal(err)
		}
		token, err := store.SignIn(ctx, " REQUESTER ", password)
		if err != nil {
			t.Fatal(err)
		}
		user, err := store.Session(ctx, token)
		if err != nil || user != requester {
			t.Fatalf("%+v %v", user, err)
		}
		if err = store.SignOut(ctx, token); err != nil {
			t.Fatal(err)
		}
		if _, err = store.Session(ctx, token); !errors.Is(err, ErrLogin) {
			t.Fatal(err)
		}
	})
	now := time.Now().UTC().Truncate(time.Second)
	start := now.Add(72 * time.Hour)
	input := func(service int16, offset time.Duration) Input {
		return Input{Key: NewKey(), ServiceID: service, Title: "Scheduled platform maintenance", TitleTR: "Planlı platform bakımı",
			Impact: "medium", Reason: "Reduce request timeouts.", Rollback: "Restore the original cache plan.",
			Start: start.Add(offset), End: start.Add(offset + time.Hour), Zone: "UTC"}
	}
	create := func(item Input) int64 {
		t.Helper()
		id, err := store.Submit(ctx, requester, item)
		must(err)
		return id
	}
	decide := func(user User, id int64, action string) error {
		return store.Decide(ctx, user, id, action, "Verified change window.", now)
	}
	t.Run("overlap blocks same-service approvals and adjacent windows are allowed", func(t *testing.T) {
		first := input(1, 0)
		id := create(first)
		if retry := create(first); retry != id {
			t.Fatalf("duplicate request returned %d, expected %d", retry, id)
		}
		changed := first
		changed.Title = "Different title"
		if _, err := store.Submit(ctx, requester, changed); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
		if err := decide(requester, id, "approved"); !errors.Is(err, ErrForbidden) {
			t.Fatal(err)
		}
		if err := decide(another, id, "cancelled"); !errors.Is(err, ErrForbidden) {
			t.Fatal(err)
		}
		must(decide(approver, id, "approved"))
		conflict := create(input(1, 30*time.Minute))
		detail, err := store.Detail(ctx, conflict)
		must(err)
		if detail.Conflicts != 1 {
			t.Fatal(detail.Conflicts)
		}
		if err = decide(approver, conflict, "approved"); !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
		detail, err = store.Detail(ctx, conflict)
		must(err)
		if detail.State != "pending" {
			t.Fatal(detail.State)
		}
		events, err := store.Events(ctx, conflict)
		must(err)
		if len(events) != 1 || events[0].Action != "submitted" {
			t.Fatal(events)
		}
		must(decide(approver, create(input(1, time.Hour)), "approved"))
		must(decide(approver, create(input(2, 0)), "approved"))
		must(decide(approver, id, "cancelled"))
		must(decide(approver, conflict, "declined"))
		if err := decide(approver, conflict, "declined"); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
		events, err = store.Events(ctx, id)
		must(err)
		if len(events) != 3 || events[0].Action != "cancelled" || events[1].Actor != "approver" {
			t.Fatal(events)
		}
		rows, err := store.List(ctx, Filters{State: "declined", Query: "platform", Service: 1})
		must(err)
		if len(rows) != 1 || rows[0].ID != conflict {
			t.Fatal(rows)
		}
		metrics, err := store.Summary(ctx)
		must(err)
		if metrics.Approved != 2 || metrics.Services != 4 {
			t.Fatal(metrics)
		}
	})
	t.Run("simultaneous approval makes exactly one reservation", func(t *testing.T) {
		one, two := create(input(3, 0)), create(input(3, time.Minute))
		startSignal := make(chan struct{})
		results := make(chan error, 2)
		for _, id := range []int64{one, two} {
			go func() { <-startSignal; results <- decide(approver, id, "approved") }()
		}
		close(startSignal)
		successes, conflicts := 0, 0
		for range 2 {
			err := <-results
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrConflict):
				conflicts++
			default:
				t.Fatal(err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatalf("successes=%d conflicts=%d", successes, conflicts)
		}
	})
	t.Run("expiry and validation protect decisions and owner cancellation is audited", func(t *testing.T) {
		id := create(input(4, 0))
		if err := store.Decide(ctx, approver, id, "approved", "Verified change window.", start); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
		if err := store.Decide(ctx, approver, id, "approved", "tiny", now); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
		must(decide(requester, id, "cancelled"))
		if _, err := store.Detail(ctx, -1); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
		if err := decide(approver, -1, "approved"); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
		if _, err := store.Submit(ctx, approver, input(4, 0)); !errors.Is(err, ErrForbidden) {
			t.Fatal(err)
		}
		invalid := input(200, 0)
		if _, err := store.Submit(ctx, requester, invalid); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	})
}
