package web

import (
	"bytes"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yunusemrekayadev/change-window/internal/schedule"
)

//go:embed templates/*.html static/*
var embedded embed.FS

type server struct {
	store         *schedule.Store
	tpl           *template.Template
	origin        string
	secure, demo  bool
	mu            sync.Mutex
	loginAttempts map[string]attempt
}
type attempt struct {
	count int
	until time.Time
}

type page struct {
	Lang, Path, Switch, CSRF, Screen, Zone, Problem, Notice, FilterURL string
	Demo, CanReview, CanCancel                                         bool
	User                                                               schedule.User
	Rows                                                               []schedule.Change
	Services                                                           []schedule.Service
	Change                                                             schedule.Change
	Events                                                             []schedule.Event
	Metrics                                                            schedule.Metrics
	Filters                                                            schedule.Filters
	Zones, States, Impacts                                             []string
	Form                                                               url.Values
}

func New(store *schedule.Store, origin string, secure, demo bool) (http.Handler, error) {
	source, err := template.New("change-window").Funcs(template.FuncMap{
		"t": translate, "date": date, "window": window, "label": label, "path": localizedPath,
	}).ParseFS(embedded, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s := &server{store: store, tpl: source, origin: strings.TrimSuffix(origin, "/"), secure: secure, demo: demo,
		loginAttempts: make(map[string]attempt)}
	static, err := fs.Sub(embedded, "static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/tr", http.StatusSeeOther) })
	for _, language := range []string{"en", "tr"} {
		register := func(method, suffix string, handler http.HandlerFunc) {
			mux.HandleFunc(method+" /"+language+suffix, func(w http.ResponseWriter, r *http.Request) {
				r.SetPathValue("lang", language)
				handler(w, r)
			})
		}
		register("GET", "/login", s.login)
		register("POST", "/login", s.signIn)
		register("POST", "/logout", s.signOut)
		register("GET", "", s.auth(s.board))
		register("GET", "/schedule", s.auth(s.board))
		register("GET", "/changes/new", s.auth(s.newChange))
		register("POST", "/changes/new", s.auth(s.submit))
		register("GET", "/changes/{id}", s.auth(s.detail))
		register("POST", "/changes/{id}", s.auth(s.decide))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self'; style-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	}), nil
}

type action func(http.ResponseWriter, *http.Request, page)

func (s *server) auth(next action) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.base(w, r)
		if !ok {
			return
		}
		if p.User.Name == "" {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", localizedPath(p.Lang, "/login"))
				w.WriteHeader(http.StatusOK)
			} else {
				http.Redirect(w, r, localizedPath(p.Lang, "/login"), http.StatusSeeOther)
			}
			return
		}
		if r.Method == http.MethodPost && !s.form(w, r, p.CSRF) {
			s.problem(w, p, schedule.ErrForbidden)
			return
		}
		next(w, r, p)
	}
}

func (s *server) base(w http.ResponseWriter, r *http.Request) (page, bool) {
	lang := r.PathValue("lang")
	if lang != "tr" && lang != "en" {
		http.NotFound(w, r)
		return page{}, false
	}
	suffix := strings.TrimPrefix(r.URL.EscapedPath(), "/"+lang)
	other := "tr"
	if lang == "tr" {
		other = "en"
	}
	alternate := localizedPath(other, suffix)
	if r.URL.RawQuery != "" {
		alternate += "?" + r.URL.RawQuery
	}
	p := page{Lang: lang, Path: r.URL.Path, Switch: alternate, Demo: s.demo, Zones: schedule.Zones,
		States: schedule.States, Impacts: schedule.Impacts, Zone: "Europe/Istanbul", Form: make(url.Values)}
	if cookie, err := r.Cookie("cw_session"); err == nil {
		user, err := s.store.Session(r.Context(), cookie.Value)
		if err != nil && !errors.Is(err, schedule.ErrLogin) {
			s.problem(w, p, err)
			return p, false
		}
		p.User = user
	}
	if token, err := r.Cookie("cw_csrf"); err == nil && len(token.Value) == 43 {
		p.CSRF = token.Value
	} else if r.Method == http.MethodGet {
		p.CSRF = schedule.Secret()
		s.cookie(w, "cw_csrf", p.CSRF, 8*60*60)
	}
	return p, true
}

func (s *server) form(w http.ResponseWriter, r *http.Request, csrf string) bool {
	if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 24<<10)
	return r.ParseForm() == nil && csrf != "" && subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(csrf)) == 1
}

func (s *server) cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age, Secure: s.secure, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if _, err := s.store.Services(r.Context()); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintln(w, `{"status":"unavailable"}`)
		return
	}
	fmt.Fprintln(w, `{"status":"ok"}`)
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	p, ok := s.base(w, r)
	if !ok {
		return
	}
	if p.User.Name != "" {
		http.Redirect(w, r, localizedPath(p.Lang, ""), http.StatusSeeOther)
		return
	}
	p.Screen = "login"
	s.render(w, p, "layout", http.StatusOK)
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	p, ok := s.base(w, r)
	if !ok {
		return
	}
	if !s.form(w, r, p.CSRF) {
		s.problem(w, p, schedule.ErrForbidden)
		return
	}
	if p.User.Name != "" {
		http.Redirect(w, r, localizedPath(p.Lang, ""), http.StatusSeeOther)
		return
	}
	p.Screen = "login"
	if !s.allowLogin(r.RemoteAddr, time.Now()) {
		p.Problem = "limited"
		s.render(w, p, "layout", http.StatusTooManyRequests)
		return
	}
	token, err := s.store.SignIn(r.Context(), r.PostForm.Get("username"), r.PostForm.Get("password"))
	if errors.Is(err, schedule.ErrLogin) {
		p.Problem = err.Error()
		s.render(w, p, "layout", http.StatusUnauthorized)
		return
	}
	if err != nil {
		s.problem(w, p, err)
		return
	}
	s.cookie(w, "cw_session", token, 8*60*60)
	s.cookie(w, "cw_csrf", schedule.Secret(), 8*60*60)
	http.Redirect(w, r, localizedPath(p.Lang, ""), http.StatusSeeOther)
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request) {
	s.auth(func(w http.ResponseWriter, r *http.Request, p page) {
		cookie, _ := r.Cookie("cw_session")
		if err := s.store.SignOut(r.Context(), cookie.Value); err != nil {
			s.problem(w, p, err)
			return
		}
		s.cookie(w, "cw_session", "", -1)
		s.cookie(w, "cw_csrf", "", -1)
		http.Redirect(w, r, localizedPath(p.Lang, "/login"), http.StatusSeeOther)
	})(w, r)
}

func (s *server) allowLogin(address string, now time.Time) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.loginAttempts) >= 2048 {
		for ip, value := range s.loginAttempts {
			if !value.until.After(now) {
				delete(s.loginAttempts, ip)
			}
		}
		if _, exists := s.loginAttempts[host]; !exists && len(s.loginAttempts) >= 2048 {
			return false
		}
	}
	entry := s.loginAttempts[host]
	if !entry.until.After(now) {
		entry = attempt{until: now.Add(time.Minute)}
	}
	if entry.count >= 12 {
		return false
	}
	entry.count++
	s.loginAttempts[host] = entry
	return true
}

func (s *server) board(w http.ResponseWriter, r *http.Request, p page) {
	p.Screen = "board"
	if strings.HasSuffix(p.Path, "/schedule") {
		p.Screen = "schedule"
	}
	p.Filters = schedule.ParseFilters(r.URL.Query())
	if zone := r.URL.Query().Get("zone"); slices.Contains(schedule.Zones, zone) {
		p.Zone = zone
	}
	p.FilterURL = localizedPath(p.Lang, "/schedule")
	var err error
	p.Rows, err = s.store.List(r.Context(), p.Filters)
	if err != nil {
		s.problem(w, p, err)
		return
	}
	p.Services, err = s.store.Services(r.Context())
	if err != nil {
		s.problem(w, p, err)
		return
	}
	w.Header().Add("Vary", "HX-Request")
	w.Header().Add("Vary", "HX-History-Restore-Request")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		s.render(w, p, "partial", http.StatusOK)
		return
	}
	if p.Screen == "board" {
		p.Metrics, err = s.store.Summary(r.Context())
		if err != nil {
			s.problem(w, p, err)
			return
		}
	}
	s.render(w, p, "layout", http.StatusOK)
}

func (s *server) newChange(w http.ResponseWriter, r *http.Request, p page) {
	if p.User.Role != "requester" {
		s.problem(w, p, schedule.ErrForbidden)
		return
	}
	p.Form.Set("key", schedule.NewKey())
	p.Form.Set("zone", p.Zone)
	p.Form.Set("impact", "medium")
	s.renderForm(w, r, p, http.StatusOK)
}

func (s *server) renderForm(w http.ResponseWriter, r *http.Request, p page, status int) {
	p.Screen = "new"
	var err error
	p.Services, err = s.store.Services(r.Context())
	if err != nil {
		s.problem(w, p, err)
		return
	}
	s.render(w, p, "layout", status)
}

func (s *server) submit(w http.ResponseWriter, r *http.Request, p page) {
	if p.User.Role != "requester" {
		s.problem(w, p, schedule.ErrForbidden)
		return
	}
	p.Form = r.PostForm
	input, err := schedule.ParseInput(r.PostForm, time.Now())
	if err != nil {
		p.Problem = err.Error()
		s.renderForm(w, r, p, http.StatusUnprocessableEntity)
		return
	}
	id, err := s.store.Submit(r.Context(), p.User, input)
	if errors.Is(err, schedule.ErrInvalid) || errors.Is(err, schedule.ErrStale) {
		p.Problem = err.Error()
		s.renderForm(w, r, p, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		s.problem(w, p, err)
		return
	}
	http.Redirect(w, r, localizedPath(p.Lang, fmt.Sprintf("/changes/%d?notice=submitted", id)), http.StatusSeeOther)
}

func (s *server) detail(w http.ResponseWriter, r *http.Request, p page) {
	if r.URL.Query().Get("notice") == "submitted" || r.URL.Query().Get("notice") == "updated" {
		p.Notice = r.URL.Query().Get("notice")
	}
	s.renderDetail(w, r, p, http.StatusOK)
}

func (s *server) renderDetail(w http.ResponseWriter, r *http.Request, p page, status int) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		s.problem(w, p, schedule.ErrMissing)
		return
	}
	p.Change, err = s.store.Detail(r.Context(), id)
	if err != nil {
		s.problem(w, p, err)
		return
	}
	p.Events, err = s.store.Events(r.Context(), id)
	if err != nil {
		s.problem(w, p, err)
		return
	}
	p.Screen = "detail"
	p.Zone = p.Change.Zone
	now := time.Now()
	p.CanReview = p.User.Approver() && p.Change.State == "pending"
	p.CanCancel = p.Change.CanCancel(p.User) && (p.Change.State != "approved" || p.Change.Start.After(now))
	s.render(w, p, "layout", status)
}

func (s *server) decide(w http.ResponseWriter, r *http.Request, p page) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		s.problem(w, p, schedule.ErrMissing)
		return
	}
	err = s.store.Decide(r.Context(), p.User, id, r.PostForm.Get("action"), r.PostForm.Get("note"), time.Now())
	switch {
	case errors.Is(err, schedule.ErrConflict), errors.Is(err, schedule.ErrStale), errors.Is(err, schedule.ErrInvalid):
		p.Problem = err.Error()
		p.Form = r.PostForm
		s.renderDetail(w, r, p, http.StatusConflict)
	case err != nil:
		s.problem(w, p, err)
	default:
		http.Redirect(w, r, localizedPath(p.Lang, fmt.Sprintf("/changes/%d?notice=updated", id)), http.StatusSeeOther)
	}
}

func (s *server) problem(w http.ResponseWriter, p page, err error) {
	p.Screen = "error"
	p.Problem = err.Error()
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, schedule.ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, schedule.ErrMissing):
		status = http.StatusNotFound
	default:
		log.Printf("request: %v", err)
		p.Problem = "unavailable"
	}
	s.render(w, p, "layout", status)
}

func (s *server) render(w http.ResponseWriter, p page, name string, status int) {
	var output bytes.Buffer
	if err := s.tpl.ExecuteTemplate(&output, name, p); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, translate(p.Lang, "unavailable"), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(output.Bytes())
}

func localizedPath(language, suffix string) string { return "/" + language + suffix }
