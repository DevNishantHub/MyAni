package backend

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type testPushTransport func(*http.Request) (*http.Response, error)

func (send testPushTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return send(request)
}

func TestDispatchDueReminderOnce(t *testing.T) {
	database := os.Getenv("MYANI_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("set MYANI_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	const endpoint = "https://fcm.googleapis.com/fcm/send/myani-test"
	deliveries := 0
	client := pushClient
	pushClient = &http.Client{Transport: testPushTransport(func(request *http.Request) (*http.Response, error) {
		deliveries++
		if request.URL.String() != endpoint || request.Header.Get("Authorization") == "" || request.Header.Get("Content-Encoding") != "aes128gcm" {
			t.Error("push request is missing its destination, authentication, or encoding")
		}
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	t.Cleanup(func() { pushClient = client })

	app, err := New(Config{DatabaseURL: database, Email: "owner@example.test", Password: "disposable-test-account"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	app.stop()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	data, err := json.Marshal(map[string]any{"endpoint": endpoint, "keys": map[string]string{
		"p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		"auth":   base64.RawURLEncoding.EncodeToString(auth),
	}})
	if err != nil {
		t.Fatal(err)
	}
	var device, reminder int
	if err := app.db.QueryRow(`INSERT INTO push_devices(endpoint, subscription) VALUES ($1,$2) RETURNING id`, endpoint, data).Scan(&device); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.db.Exec(`DELETE FROM push_devices WHERE id = $1`, device) })
	if err := app.db.QueryRow(`INSERT INTO release_reminders(device_id, title, episode, track, air_at, timezone, next_attempt)
		VALUES ($1, 'Test anime', 2, 'dub', now(), 'Asia/Kolkata', now()) RETURNING id`, device).Scan(&reminder); err != nil {
		t.Fatal(err)
	}
	if dispatched, err := app.dispatchReminder(context.Background()); err != nil || !dispatched {
		t.Fatalf("dispatch due reminder: dispatched=%v err=%v", dispatched, err)
	}
	var state string
	if err := app.db.QueryRow(`SELECT state FROM release_reminders WHERE id = $1`, reminder).Scan(&state); err != nil || state != "sent" {
		t.Fatalf("reminder state=%q err=%v", state, err)
	}
	if dispatched, err := app.dispatchReminder(context.Background()); err != nil || dispatched || deliveries != 1 {
		t.Fatalf("duplicate dispatch: dispatched=%v deliveries=%d err=%v", dispatched, deliveries, err)
	}
}
