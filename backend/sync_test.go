package backend

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type collectionTransport func(*http.Request) (*http.Response, error)

func (send collectionTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return send(request)
}

func TestSyncKeepsRemoteTitlesAndPriorCopyOnFailure(t *testing.T) {
	database := os.Getenv("MYANI_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("set MYANI_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	db, err := sql.Open("pgx", database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	app := &App{db: db, malToken: "disposable-token"}
	ctx := context.Background()
	if err := app.initialize(ctx, Config{Email: "owner@example.test", Password: "disposable-test-account"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sync_accounts(provider,account,enabled) VALUES ('kitsu','12345',true),('bangumi','test-user',true),('mal','test-user',true)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(`DELETE FROM sync_items WHERE account IN ('12345','test-user')`)
		db.Exec(`DELETE FROM sync_accounts WHERE account IN ('12345','test-user')`)
	})
	fixture := func(body string, status int) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	}
	kitsuPhase := 0
	before := syncClient
	syncClient = &http.Client{Transport: collectionTransport(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Host {
		case "kitsu.app":
			if kitsuPhase == 2 {
				return fixture(`{}`, 503)
			}
			if request.URL.Query().Get("page[offset]") == "20" {
				return fixture(`{"data":[{"attributes":{"status":"planned"},"relationships":{"media":{"data":{"type":"manga","id":"31"}}}}],
					"included":[{"type":"manga","id":"31","attributes":{"canonicalTitle":"A webtoon","subtype":"webtoon","chapterCount":24}}]}`, 200)
			}
			page := `{"data":[{"attributes":{"status":"current","progress":2,"ratingTwenty":15},"relationships":{"media":{"data":{"type":"anime","id":"8"}}}}],
				"included":[{"type":"anime","id":"8","attributes":{"canonicalTitle":"A web animation","episodeCount":12}}]`
			if kitsuPhase == 0 {
				page += `,"links":{"next":"https://kitsu.app/api/edge/users/12345/library-entries?page[offset]=20"}`
			}
			return fixture(page+`}`, 200)
		case "api.bgm.tv":
			if request.URL.Query().Get("subject_type") == "2" {
				return fixture(`{"total":1,"data":[{"subject_id":234,"type":3,"rate":8,"ep_status":3,"subject":{"name":"A donghua","eps":8}}]}`, 200)
			}
			return fixture(`{"total":0,"data":[]}`, 200)
		case "api.myanimelist.net":
			if request.Header.Get("Authorization") != "Bearer disposable-token" {
				t.Error("MyAnimeList should receive its configured bearer token")
			}
			if request.URL.Path == "/v2/users/@me" {
				return fixture(`{"name":"test-user"}`, 200)
			}
			if strings.HasSuffix(request.URL.Path, "/animelist") {
				return fixture(`{"data":[{"node":{"id":9,"title":"A MAL title","num_episodes":24},"list_status":{"status":"watching","score":9,"num_episodes_watched":2}}]}`, 200)
			}
			return fixture(`{"data":[]}`, 200)
		default:
			t.Fatalf("Unexpected provider host: %s", request.URL.Host)
			return nil, nil
		}
	})}
	t.Cleanup(func() { syncClient = before })
	for provider, expected := range map[string]int{"kitsu": 2, "bangumi": 1, "mal": 1} {
		if count, err := app.pullSync(ctx, provider); err != nil || count != expected {
			t.Fatalf("%s refresh returned %d titles: %v", provider, count, err)
		}
	}
	kitsuPhase = 1
	if count, err := app.pullSync(ctx, "kitsu"); err != nil || count != 1 {
		t.Fatalf("second Kitsu refresh returned %d titles: %v", count, err)
	}
	kitsuPhase = 2
	if _, err := app.pullSync(ctx, "kitsu"); err == nil {
		t.Fatal("failed refresh should return an error")
	}
	var retained int
	if err := db.QueryRow(`SELECT count(*) FROM sync_items WHERE provider='kitsu' AND account='12345'`).Scan(&retained); err != nil || retained != 2 {
		t.Fatalf("retained %d Kitsu titles: %v", retained, err)
	}
}
