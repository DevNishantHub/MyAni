package backend

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestEpisodesDefaultsToFirstPage(t *testing.T) {
	database := os.Getenv("MYANI_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("set MYANI_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	db, err := sql.Open("pgx", database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{db: db}
	cfg := Config{Email: "owner@example.test", Password: "disposable-test-account"}
	if err := app.initialize(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	create := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"title":"Paged episodes fixture","format":"Donghua","episodes":101}`))
	created := httptest.NewRecorder()
	app.addCustomAnimation(created, create)
	var saved entry
	if created.Code != http.StatusOK || json.Unmarshal(created.Body.Bytes(), &saved) != nil {
		t.Fatalf("create test title: %d %s", created.Code, created.Body.String())
	}
	id := strconv.Itoa(saved.Anime.ID)
	defer db.Exec("DELETE FROM watchlist WHERE id = $1", saved.Anime.ID)

	for _, test := range []struct {
		name    string
		query   string
		status  int
		first   int
		count   int
		hasNext bool
	}{
		{"omitted", "", http.StatusOK, 1, 100, true},
		{"explicit first", "?page=1", http.StatusOK, 1, 100, true},
		{"second", "?page=2", http.StatusOK, 101, 1, false},
		{"empty", "?page=", http.StatusBadRequest, 0, 0, false},
		{"zero", "?page=0", http.StatusBadRequest, 0, 0, false},
		{"out of range", "?page=10001", http.StatusBadRequest, 0, 0, false},
		{"nonnumeric", "?page=invalid", http.StatusBadRequest, 0, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/"+test.query, nil)
			req.SetPathValue("id", id)
			res := httptest.NewRecorder()
			app.episodes(res, req)
			if res.Code != test.status {
				t.Fatalf("status = %d, want %d: %s", res.Code, test.status, res.Body.String())
			}
			if test.status != http.StatusOK {
				return
			}
			var result struct {
				Episodes []episodeRow
				HasNext  bool
			}
			if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Episodes) != test.count || result.Episodes[0].Number != test.first || result.HasNext != test.hasNext {
				t.Fatalf("unexpected page: %+v", result)
			}
		})
	}
}
