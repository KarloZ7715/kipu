package httpapi_test

import (
	"errors"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/httpapi"
)

// Markers stand for personal data and purchased products. None of them may
// reach a log.
const (
	markerName    = "Markerpiiname"
	markerEmail   = "markerpiiemail@example.com"
	markerDoc     = "9182736455"
	markerProduct = "Markerpiiproduct"
	markerSecret  = "Markerpiisecret"

	// allMarkers is what a careless error or panic value would carry.
	allMarkers = markerName + " " + markerEmail + " " + markerDoc + " " + markerProduct + " " + markerSecret
)

// captureLogs collects what the process logs or prints until the test ends.
// Callers must not run in parallel, since it replaces process-wide writers.
func captureLogs(t *testing.T) func() string {
	t.Helper()

	out, err := os.CreateTemp(t.TempDir(), "log")
	if err != nil {
		t.Fatalf("create log file: %v", err)
	}
	logger, writer, flags := slog.Default(), log.Writer(), log.Flags()
	stdout, stderr := os.Stdout, os.Stderr
	t.Cleanup(func() {
		slog.SetDefault(logger)
		log.SetOutput(writer)
		log.SetFlags(flags)
		os.Stdout, os.Stderr = stdout, stderr
		_ = out.Close()
	})

	os.Stdout, os.Stderr = out, out
	// This also sends the standard logger to the handler.
	slog.SetDefault(slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug})))

	return func() string {
		data, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatalf("read logs: %v", err)
		}
		return string(data)
	}
}

func assertNoMarkers(t *testing.T, logs string) {
	t.Helper()

	lower := strings.ToLower(logs)
	for _, marker := range strings.Fields(allMarkers) {
		if strings.Contains(lower, strings.ToLower(marker)) {
			t.Errorf("logs hold %q:\n%s", marker, logs)
		}
	}
}

// logServer serves h with the API's ErrorLog.
func logServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()

	srv := httptest.NewUnstartedServer(h)
	srv.Config.ErrorLog = httpapi.NewErrorLog(slog.Default())
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

// send makes a request and returns its status, or 0 when the server closed the
// connection without answering, as it does after a panic.
func send(t *testing.T, client *http.Client, method, url, body string, cookies ...*http.Cookie) (int, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Referer", "https://kipu.test/?q="+markerName)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = res.Body.Close() }()

	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return res.StatusCode, string(data)
}

type failingSessionStore struct{}

func (failingSessionStore) Find(string) ([]byte, bool, error) {
	return nil, false, errors.New("session store: " + allMarkers)
}
func (failingSessionStore) Commit(string, []byte, time.Time) error { return nil }
func (failingSessionStore) Delete(string) error                    { return nil }

func TestPanicLogHoldsNoPanicValue(t *testing.T) {
	logs := captureLogs(t)
	srv := logServer(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		// A value that imitates the header of a stack must not pass for one.
		panic(allMarkers + "\ngoroutine 1 [running]:\n" + allMarkers)
	}))

	send(t, srv.Client(), http.MethodGet, srv.URL+"/?q="+markerName, "")
	srv.Close()

	got := logs()
	if !strings.Contains(got, "http handler panicked") || !strings.Contains(got, "TestPanicLogHoldsNoPanicValue") {
		t.Errorf("logs do not report the panic with its stack:\n%s", got)
	}
	assertNoMarkers(t, got)
}

func TestSessionStoreErrorLogHoldsNoErrorText(t *testing.T) {
	logs := captureLogs(t)
	sessions := auth.NewSessionManager(failingSessionStore{}, false)
	srv := logServer(t, httpapi.New(nil, sessions))

	status, body := send(t, srv.Client(), http.MethodGet, srv.URL+"/auth/me", "", &http.Cookie{
		Name: auth.SessionCookieName, Value: markerSecret,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	srv.Close()

	if status != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500 (body=%s)", status, body)
	}
	got := logs()
	if !strings.Contains(got, "session store failed") {
		t.Errorf("logs do not report the session store failure:\n%s", got)
	}
	assertNoMarkers(t, got)
}

// TestRejectedInputIsNotLogged covers input refused before any query, so it
// needs no database.
func TestRejectedInputIsNotLogged(t *testing.T) {
	logs := captureLogs(t)
	srv := logServer(t, httpapi.New(nil, auth.NewSessionManager(failingSessionStore{}, false)))

	for _, c := range []struct {
		body string
		want int
	}{
		{`{"email":"` + markerName + `","password":"` + markerSecret + `"}`, http.StatusUnprocessableEntity},
		{`{"email":"` + markerEmail + `","password":"` + markerSecret + `","` + markerDoc + `":1}`, http.StatusUnprocessableEntity},
		{`{"email":"` + markerEmail + `",` + markerProduct, http.StatusBadRequest},
	} {
		if status, body := send(t, srv.Client(), http.MethodPost, srv.URL+"/auth/login", c.body); status != c.want {
			t.Errorf("login %s = %d, want %d (body=%s)", c.body, status, c.want, body)
		}
	}
	srv.Close()

	assertNoMarkers(t, logs())
}
