package schedule

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed schema.sql
var schemaFiles embed.FS

type Store struct {
	Pool      *pgxpool.Pool
	dummyHash []byte
}

func Open(ctx context.Context, config *pgxpool.Config) (*Store, error) {
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("unused-"+NewKey()), 12)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{Pool: pool, dummyHash: hash}, nil
}

func (s *Store) Migrate(ctx context.Context) error {
	script, err := schemaFiles.ReadFile("schema.sql")
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(867321001)"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, string(script), pgx.QueryExecModeSimpleProtocol)
		return err
	})
}

func (s *Store) EnsureUser(ctx context.Context, user User, password string) error {
	if len(password) < 14 || len(password) > 72 {
		return fmt.Errorf("password for %s must be 14–72 bytes", user.Name)
	}
	var current []byte
	err := s.Pool.QueryRow(ctx, "SELECT password_hash FROM users WHERE username=$1", user.Name).Scan(&current)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && bcrypt.CompareHashAndPassword(current, []byte(password)) == nil {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO users VALUES ($1,$2,$3)
        ON CONFLICT(username) DO UPDATE SET password_hash=excluded.password_hash`, user.Name, user.Role, hash)
	return err
}

func (s *Store) SignIn(ctx context.Context, name, password string) (string, error) {
	if len(name) > 40 || len(password) > 72 {
		return "", ErrLogin
	}
	var hash []byte
	err := s.Pool.QueryRow(ctx, "SELECT password_hash FROM users WHERE username=$1",
		strings.ToLower(strings.TrimSpace(name))).Scan(&hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	found := err == nil
	if !found {
		hash = s.dummyHash
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || !found {
		return "", ErrLogin
	}
	token := Secret()
	_, err = s.Pool.Exec(ctx, `INSERT INTO sessions VALUES ($1,$2,now()+interval '8 hours')`,
		tokenHash(token), strings.ToLower(strings.TrimSpace(name)))
	return token, err
}

func (s *Store) Session(ctx context.Context, token string) (User, error) {
	var user User
	if len(token) != 43 {
		return user, ErrLogin
	}
	err := s.Pool.QueryRow(ctx, `SELECT u.username,u.role FROM sessions x JOIN users u USING(username)
        WHERE x.token_hash=$1 AND x.expires_at>now()`, tokenHash(token)).Scan(&user.Name, &user.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrLogin
	}
	return user, err
}

func (s *Store) SignOut(ctx context.Context, token string) error {
	_, err := s.Pool.Exec(ctx, "DELETE FROM sessions WHERE token_hash=$1", tokenHash(token))
	return err
}

func (s *Store) PurgeSessions(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, "DELETE FROM sessions WHERE expires_at <= now()")
	return err
}

func (s *Store) Services(ctx context.Context) ([]Service, error) {
	rows, err := s.Pool.Query(ctx, "SELECT id,name,name_tr FROM services ORDER BY id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Service, error) {
		var service Service
		err := row.Scan(&service.ID, &service.Name, &service.Turkish)
		return service, err
	})
}

const changeSelect = `SELECT c.id,s.id,s.name,s.name_tr,c.title,c.title_tr,c.impact,c.reason,c.rollback_plan,
    c.start_at,c.end_at,c.original_zone,c.state,c.requested_by,
    (SELECT count(*) FROM changes a WHERE a.state='approved' AND a.service_id=c.service_id AND a.id<>c.id
      AND tstzrange(a.start_at,a.end_at,'[)') && tstzrange(c.start_at,c.end_at,'[)'))
    FROM changes c JOIN services s ON s.id=c.service_id `

func readChange(row pgx.Row) (Change, error) {
	var c Change
	err := row.Scan(&c.ID, &c.Service.ID, &c.Service.Name, &c.Service.Turkish, &c.Title, &c.TitleTR, &c.Impact, &c.Reason,
		&c.Rollback, &c.Start, &c.End, &c.Zone, &c.State, &c.Requester, &c.Conflicts)
	return c, err
}

func (s *Store) List(ctx context.Context, filters Filters) ([]Change, error) {
	rows, err := s.Pool.Query(ctx, changeSelect+`WHERE ($1='' OR c.state=$1) AND ($2::smallint=0 OR s.id=$2)
        AND ($3='' OR strpos(lower(concat_ws(' ',c.title,c.title_tr,s.name,s.name_tr,'CW-'||lpad(c.id::text,4,'0'))),lower($3))>0)
        ORDER BY (c.end_at < now()), CASE WHEN c.end_at >= now() THEN c.start_at END,
            CASE WHEN c.end_at < now() THEN c.start_at END DESC, c.id LIMIT 100`, filters.State, filters.Service, filters.Query)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Change, error) { return readChange(row) })
}

func (s *Store) Summary(ctx context.Context) (Metrics, error) {
	var m Metrics
	err := s.Pool.QueryRow(ctx, `SELECT
         count(*) FILTER(WHERE c.state='approved' AND c.end_at>now()),
         count(*) FILTER(WHERE c.state='pending'),
         count(*) FILTER(WHERE c.state='pending' AND EXISTS(
           SELECT 1 FROM changes a WHERE a.service_id=c.service_id AND a.state='approved'
           AND tstzrange(a.start_at,a.end_at,'[)') && tstzrange(c.start_at,c.end_at,'[)'))),
         (SELECT count(*) FROM services) FROM changes c`).Scan(&m.Approved, &m.Pending, &m.Conflicts, &m.Services)
	return m, err
}

func (s *Store) Detail(ctx context.Context, id int64) (Change, error) {
	c, err := readChange(s.Pool.QueryRow(ctx, changeSelect+"WHERE c.id=$1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrMissing
	}
	return c, err
}

func (s *Store) Events(ctx context.Context, id int64) ([]Event, error) {
	rows, err := s.Pool.Query(ctx, "SELECT action,actor,note,recorded_at FROM change_events WHERE change_id=$1 ORDER BY id DESC", id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Event, error) {
		var event Event
		err := row.Scan(&event.Action, &event.Actor, &event.Note, &event.At)
		return event, err
	})
}

func (s *Store) Submit(ctx context.Context, user User, input Input) (int64, error) {
	if user.Role != "requester" {
		return 0, ErrForbidden
	}
	var id int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO changes
            (request_key,service_id,title,title_tr,impact,reason,rollback_plan,start_at,end_at,original_zone,requested_by)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
            ON CONFLICT(request_key) DO NOTHING RETURNING id`,
			input.Key, input.ServiceID, input.Title, input.TitleTR, input.Impact, input.Reason, input.Rollback,
			input.Start, input.End, input.Zone, user.Name).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM changes WHERE request_key=$1 AND requested_by=$2 AND
                (service_id,title,impact,reason,rollback_plan,start_at,end_at,original_zone)=($3,$4,$5,$6,$7,$8,$9,$10)`,
				input.Key, user.Name, input.ServiceID, input.Title, input.Impact, input.Reason, input.Rollback, input.Start, input.End, input.Zone).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrStale
			}
			return err
		}
		if err != nil {
			return translateDB(err)
		}
		_, err = tx.Exec(ctx, "INSERT INTO change_events(change_id,actor,action) VALUES($1,$2,'submitted')", id, user.Name)
		return err
	})
	return id, err
}

func (s *Store) Decide(ctx context.Context, user User, id int64, action, note string, now time.Time) error {
	note = strings.TrimSpace(note)
	if action != "approved" && action != "declined" && action != "cancelled" {
		return ErrInvalid
	}
	if !validText(note, 8, 700) {
		return ErrInvalid
	}
	if action != "cancelled" && !user.Approver() {
		return ErrForbidden
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var state, owner string
		var start time.Time
		// Serialize decisions for the same service before checking the approved-range constraint.
		var serviceID int16
		err := tx.QueryRow(ctx, `SELECT s.id FROM services s JOIN changes c ON c.service_id=s.id
            WHERE c.id=$1 FOR UPDATE OF s`, id).Scan(&serviceID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMissing
		}
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, "SELECT state,requested_by,start_at FROM changes WHERE id=$1 FOR UPDATE", id).
			Scan(&state, &owner, &start); err != nil {
			return err
		}
		if action == "cancelled" {
			if !user.Approver() && owner != user.Name {
				return ErrForbidden
			}
			if state != "pending" && !(state == "approved" && user.Approver() && start.After(now)) {
				return ErrStale
			}
		} else if state != "pending" || (action == "approved" && !start.After(now)) {
			return ErrStale
		}
		if _, err := tx.Exec(ctx, "UPDATE changes SET state=$1 WHERE id=$2", action, id); err != nil {
			return translateDB(err)
		}
		_, err = tx.Exec(ctx, "INSERT INTO change_events(change_id,actor,action,note) VALUES($1,$2,$3,$4)",
			id, user.Name, action, note)
		return err
	})
}

func translateDB(err error) error {
	var postgres *pgconn.PgError
	if errors.As(err, &postgres) {
		switch postgres.Code {
		case "23P01":
			return ErrConflict
		case "23503", "23514", "22001":
			return ErrInvalid
		}
	}
	return err
}

func Secret() string {
	var bytes [32]byte
	rand.Read(bytes[:])
	return base64.RawURLEncoding.EncodeToString(bytes[:])
}
func tokenHash(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}
func NewKey() string {
	var bytes [16]byte
	rand.Read(bytes[:])
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:])
}

func (s *Store) Seed(ctx context.Context, now time.Time) error {
	requester := User{"requester", "requester"}
	approver := User{"approver", "approver"}
	day := now.UTC().Truncate(24 * time.Hour)
	examples := []struct {
		title, tr, impact string
		service           int16
		days              int
		hour              int
		approve           bool
	}{
		{"Rotate payment signing keys", "Ödeme imzalama anahtarlarını yenile", "high", 1, 1, 13, true},
		{"Refresh payment gateway certificates", "Ödeme ağ geçidi sertifikalarını yenile", "medium", 1, 1, 14, false},
		{"Portal cache policy rollout", "Portal önbellek politikasını dağıt", "low", 2, 2, 9, true},
		{"Rebuild warehouse indexes", "Veri ambarı dizinlerini yeniden oluştur", "medium", 3, 3, 17, false},
		{"Edge routing maintenance", "Uç yönlendirme bakımı", "high", 4, 4, 7, true},
	}
	for index, example := range examples {
		key := fmt.Sprintf("ca000000-0000-4000-8000-%012d", index+1)
		var exists bool
		if err := s.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM changes WHERE request_key=$1)", key).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		start := day.AddDate(0, 0, example.days).Add(time.Duration(example.hour) * time.Hour)
		id, err := s.Submit(ctx, requester, Input{Key: key, ServiceID: example.service, Title: example.title, TitleTR: example.tr,
			Impact: example.impact, Reason: "Fictional maintenance request for the demo workspace.",
			Rollback: "Restore the previous configuration and verify the service health checks.",
			Zone:     "UTC", Start: start, End: start.Add(90 * time.Minute)})
		if err != nil {
			return err
		}
		if example.approve {
			if err := s.Decide(ctx, approver, id, "approved", "Reviewed the service and rollback plan.", now); err != nil {
				return err
			}
		}
	}
	return nil
}
