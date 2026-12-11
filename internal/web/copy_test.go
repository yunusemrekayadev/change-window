package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTemplatesRenderAndRequireAuthentication(t *testing.T) {
	handler, err := New(nil, "http://example.test", false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"en", "tr"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/"+language+"/login", nil))
		if recorder.Code != 200 || !strings.Contains(recorder.Body.String(), "name=\"csrf\"") ||
			!strings.Contains(recorder.Body.String(), translate(language, "login_title")) {
			t.Fatal(recorder.Code, recorder.Body.String())
		}
		request := httptest.NewRequest(http.MethodGet, "/"+language+"/schedule", nil)
		request.Header.Set("HX-Request", "true")
		recorder = httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Header().Get("HX-Redirect") != "/"+language+"/login" {
			t.Fatal(recorder.Header())
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/en/login", strings.NewReader("username=wrong")))
	if recorder.Code != 403 {
		t.Fatal(recorder.Code)
	}
}

func TestRenderingAcrossMidnightAndRateLimiting(t *testing.T) {
	at := time.Date(2026, 12, 12, 22, 30, 0, 0, time.UTC)
	if got := window(at, at.Add(time.Hour), "Europe/Istanbul", "tr"); got != "13 Ara 2026 · 01:30–02:30" {
		t.Fatal(got)
	}
	if got := window(at, at.Add(2*time.Hour), "UTC", "en"); !strings.Contains(got, "13 Dec 2026") {
		t.Fatal(got)
	}
	s := server{loginAttempts: make(map[string]attempt)}
	for range 12 {
		if !s.allowLogin("127.0.0.1:4862", at) {
			t.Fatal("allowed budget exhausted early")
		}
	}
	if s.allowLogin("127.0.0.1:4863", at) {
		t.Fatal("rate limiter ignored IP key")
	}
	if !s.allowLogin("127.0.0.1:4863", at.Add(time.Minute)) {
		t.Fatal("rate limiter did not reset")
	}
}
