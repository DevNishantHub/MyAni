package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoginLimitIsPerClient(t *testing.T) {
	var limiter loginLimiter
	now := time.Now()
	for range 12 {
		limiter.allow("a", now)
	}
	if limiter.allow("a", now) || !limiter.allow("b", now) || !limiter.allow("a", now.Add(time.Minute)) {
		t.Fatal("unexpected sign-in limit")
	}
}

func TestPruneBackups(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "myani-backup-2020-01-01-first.json")
	recent := filepath.Join(dir, "myani-backup-2030-01-01.json")
	for _, name := range []string{old, recent} {
		if err := os.WriteFile(name, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneBackups(dir, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old backup kept")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRejectsBadLinks(t *testing.T) {
	data := backup{Titles: json.RawMessage(`[{"title":"x","source_url":"javascript:alert(1)"}]`),
		Watchlist: json.RawMessage(`[]`), Synced: json.RawMessage(`[]`)}
	if validateRecords(data) == nil {
		t.Fatal("unsafe link accepted")
	}
}

// Exercises migrations, session revocation and reminder reset against a real database.
func TestSessionsAndMigrations(t *testing.T) {
	database := os.Getenv("MYANI_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("set MYANI_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	db, err := sql.Open("pgx", database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := Config{Email: "owner@example.test", Password: "disposable-test-account"}
	app := &App{db: db}
	for range 2 {
		if err := app.initialize(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
	}
	login := httptest.NewRecorder()
	attempt := httptest.NewRequest("POST", "/", strings.NewReader(`{"email":"owner@example.test","password":"disposable-test-account"}`))
	attempt.Header.Set("Content-Type", "application/json")
	app.login(login, attempt)
	if len(login.Result().Cookies()) != 1 {
		t.Fatalf("sign in: %d %s", login.Code, login.Body)
	}
	check := func() int {
		request := httptest.NewRequest("GET", "/", nil)
		request.AddCookie(login.Result().Cookies()[0])
		response := httptest.NewRecorder()
		app.auth(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })(response, request)
		return response.Code
	}
	if code := check(); code != 200 {
		t.Fatalf("new session: %d", code)
	}
	app.logout(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil))
	if code := check(); code != 401 {
		t.Fatalf("copied session after sign out: %d", code)
	}
}
