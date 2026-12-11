package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yunusemrekayadev/change-window/internal/schedule"
)

func TestHTTPWorkflowAgainstPostgreSQL(t *testing.T) {
	if os.Getenv("CW_TEST_DB") != "1" {
		t.Skip("Run against PostgreSQL with the Compose verify service.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig("")
	if err != nil {
		t.Fatal(err)
	}
	manager, err := pgxpool.NewWithConfig(ctx, config.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	schema := "cw_http_" + fmt.Sprint(time.Now().UnixNano())
	if _, err = manager.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := manager.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	store, err := schedule.Open(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Pool.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const password = "HTTP fixture test pass 29"
	must(store.Migrate(ctx))
	must(store.EnsureUser(ctx, schedule.User{Name: "requester", Role: "requester"}, password))
	must(store.EnsureUser(ctx, schedule.User{Name: "approver", Role: "approver"}, "Approver fixture pass 49"))
	handler, err := New(store, "http://example.test", false, false)
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	jar, err := cookiejar.New(nil)
	must(err)
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path string, form url.Values, headers map[string]string) (int, string, http.Header) {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, method, host.URL+path, strings.NewReader(form.Encode()))
		must(err)
		if form != nil {
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		response, err := client.Do(request)
		must(err)
		defer response.Body.Close()
		bytes, err := io.ReadAll(response.Body)
		must(err)
		return response.StatusCode, string(bytes), response.Header
	}
	token := func(body, name string) string {
		t.Helper()
		match := regexp.MustCompile(`name="` + name + `" value="([^"]+)"`).FindStringSubmatch(body)
		if len(match) != 2 {
			t.Fatalf("field %q is missing", name)
		}
		return match[1]
	}
	want := func(code, expected int, body string) {
		t.Helper()
		if code != expected {
			t.Fatalf("got %d, wanted %d: %s", code, expected, body)
		}
	}
	code, body, _ := do("GET", "/healthz", nil, nil)
	want(code, 200, body)
	code, body, _ = do("GET", "/en/login", nil, nil)
	want(code, 200, body)
	login := url.Values{"csrf": {token(body, "csrf")}, "username": {"requester"}, "password": {"invalid"}}
	code, body, _ = do("POST", "/en/login", login, nil)
	want(code, 401, body)
	login.Set("password", password)
	code, body, _ = do("POST", "/en/login", login, map[string]string{"Origin": "https://unrelated.example"})
	want(code, 403, body)
	code, body, _ = do("POST", "/en/login", login, nil)
	want(code, 303, body)
	code, body, _ = do("GET", "/en/changes/new", nil, nil)
	want(code, 200, body)
	begin := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Minute)
	form := url.Values{
		"csrf": {token(body, "csrf")}, "key": {token(body, "key")}, "title": {"HTTP test maintenance"}, "service": {"4"},
		"impact": {"low"}, "zone": {"UTC"}, "start": {begin.Format("2006-01-02T15:04")}, "end": {begin.Add(time.Hour).Format("2006-01-02T15:04")},
		"reason": {"Run a private HTTP regression."}, "rollback": {"Restore previous configuration."},
	}
	invalid := url.Values{"csrf": form["csrf"]}
	code, body, _ = do("POST", "/en/changes/new", invalid, nil)
	want(code, 422, body)
	code, body, headers := do("POST", "/en/changes/new", form, nil)
	want(code, 303, body)
	destination := headers.Get("Location")
	if !strings.HasPrefix(destination, "/en/changes/") {
		t.Fatal(destination)
	}
	code, body, _ = do("GET", destination, nil, nil)
	want(code, 200, body)
	if !strings.Contains(body, "HTTP test maintenance") || !strings.Contains(body, "Request submitted") {
		t.Fatal("detail content missing")
	}
	code, body, headers = do("GET", "/tr/schedule?service=4&zone=UTC", nil, map[string]string{"HX-Request": "true"})
	want(code, 200, body)
	if !strings.Contains(body, `id="schedule-results"`) || !strings.Contains(body, `hx-swap-oob="true"`) ||
		strings.Contains(body, "<!doctype") || !strings.Contains(headers.Get("Vary"), "HX-Request") {
		t.Fatal("response did not contain the expected htmx fragments")
	}
	decision := url.Values{"csrf": form["csrf"], "action": {"approved"}, "note": {"Attempted decision fixture."}}
	code, body, _ = do("POST", strings.Split(destination, "?")[0], decision, nil)
	want(code, 403, body)
	decision.Set("action", "cancelled")
	code, body, _ = do("POST", strings.Split(destination, "?")[0], decision, nil)
	want(code, 303, body)
	code, body, _ = do("POST", "/en/logout", url.Values{"csrf": form["csrf"]}, nil)
	want(code, 303, body)
	code, body, headers = do("GET", "/en/schedule", nil, nil)
	want(code, 303, body)
	if headers.Get("Location") != "/en/login" {
		t.Fatal(headers)
	}
}
