package backend

import (
	"context"
	"crypto/ecdh"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	webpush "github.com/SherClockHolmes/webpush-go"
)

type pushConfig struct{ private, public string }

type reminder struct {
	ID       int       `json:"id"`
	Title    string    `json:"title"`
	Episode  int       `json:"episode"`
	Track    string    `json:"track"`
	At       time.Time `json:"at"`
	Timezone string    `json:"timezone"`
	State    string    `json:"state"`
}

func (a *App) pushKey(w http.ResponseWriter, _ *http.Request) {
	respond(w, http.StatusOK, map[string]string{"publicKey": a.push.public})
}

func supportedPushEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > 2048 || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Path == "" || u.Fragment != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "fcm.googleapis.com" || host == "web.push.apple.com" || host == "updates.push.services.mozilla.com" ||
		host == "notify.windows.com" || strings.HasSuffix(host, ".notify.windows.com")
}

func (a *App) subscribe(w http.ResponseWriter, r *http.Request) {
	var subscription webpush.Subscription
	if !decode(w, r, &subscription) {
		return
	}
	public, pubErr := base64.RawURLEncoding.DecodeString(subscription.Keys.P256dh)
	auth, authErr := base64.RawURLEncoding.DecodeString(subscription.Keys.Auth)
	_, keyErr := ecdh.P256().NewPublicKey(public)
	if !supportedPushEndpoint(subscription.Endpoint) || pubErr != nil || keyErr != nil || authErr != nil || len(auth) != 16 {
		problem(w, http.StatusBadRequest, "This browser returned an unsupported push subscription.")
		return
	}
	data, err := json.Marshal(subscription)
	if err != nil {
		internalError(w, err)
		return
	}
	var device int
	err = a.db.QueryRowContext(r.Context(), `INSERT INTO push_devices(endpoint, subscription) VALUES($1,$2)
		ON CONFLICT(endpoint) DO UPDATE SET subscription = excluded.subscription RETURNING id`, subscription.Endpoint, data).Scan(&device)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int{"device": device})
}

func (a *App) unsubscribe(w http.ResponseWriter, r *http.Request) {
	var input struct{ Endpoint string }
	if !decode(w, r, &input) {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM push_devices WHERE endpoint = $1`, input.Endpoint); err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) addReminder(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Device   int
		Title    string
		Episode  int
		Track    string
		At       time.Time
		Timezone string
		Follow   bool
	}
	if !decode(w, r, &input) {
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" || utf8.RuneCountInString(input.Title) > 300 || input.Episode < 1 || input.Episode > maxEpisode ||
		(input.Track != "sub" && input.Track != "dub") || !input.At.After(time.Now()) || len(input.Timezone) > 100 || input.Timezone == "Local" {
		problem(w, http.StatusBadRequest, "Choose a title, episode, audio track, and future release time.")
		return
	}
	if _, err := time.LoadLocation(input.Timezone); err != nil || input.Timezone == "" {
		problem(w, http.StatusBadRequest, "Choose a valid timezone.")
		return
	}
	var id int
	err := a.db.QueryRowContext(r.Context(), `INSERT INTO release_reminders(device_id,title,episode,track,air_at,timezone,next_attempt,follow_schedule)
		SELECT id, $2, $3, $4, $5, $6, $5, $7 FROM push_devices WHERE id = $1
		ON CONFLICT (device_id,title,episode,track,air_at) DO UPDATE SET timezone = excluded.timezone,
			state = 'pending', attempts = 0, next_attempt = excluded.air_at, follow_schedule = excluded.follow_schedule RETURNING id`,
		input.Device, input.Title, input.Episode, input.Track, input.At, input.Timezone, input.Follow).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, http.StatusConflict, "Enable browser notifications before scheduling a reminder.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int{"id": id})
}

func (a *App) listReminders(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT id, title, episode, track, air_at, timezone, state
		FROM release_reminders ORDER BY (state = 'pending') DESC, air_at DESC LIMIT 100`)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	items := []reminder{}
	for rows.Next() {
		var item reminder
		if err := rows.Scan(&item.ID, &item.Title, &item.Episode, &item.Track, &item.At, &item.Timezone, &item.State); err != nil {
			internalError(w, err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, items)
}

func (a *App) removeReminder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM release_reminders WHERE id = $1`, id); err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) runNotifications(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		for range 10 {
			delivered, err := a.dispatchReminder(ctx)
			if err != nil && ctx.Err() == nil {
				log.Printf("release reminder worker: %v", err)
			}
			if err != nil || !delivered {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *App) dispatchReminder(ctx context.Context) (bool, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var item reminder
	var data []byte
	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT r.id, r.title, r.episode, r.track, r.air_at, r.timezone, r.attempts, d.subscription
		FROM release_reminders r JOIN push_devices d ON d.id = r.device_id
		WHERE r.state = 'pending' AND r.next_attempt <= now()
		ORDER BY r.next_attempt LIMIT 1 FOR UPDATE OF r SKIP LOCKED`).
		Scan(&item.ID, &item.Title, &item.Episode, &item.Track, &item.At, &item.Timezone, &attempts, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	state := "failed"
	if time.Since(item.At) < 6*time.Hour {
		state = a.sendReminder(ctx, item, data)
		if attempts >= 5 && state == "pending" {
			state = "failed"
		}
	}
	saved := state
	if state == "gone" {
		saved = "failed"
	}
	_, err = tx.ExecContext(ctx, `UPDATE release_reminders SET state = $2, attempts = attempts + 1,
		next_attempt = now() + interval '5 minutes' * (attempts + 1) WHERE id = $1`, item.ID, saved)
	if err != nil {
		return false, err
	}
	if state == "gone" {
		// Deleting the device also deletes its reminders.
		if _, err := tx.ExecContext(ctx, `DELETE FROM push_devices WHERE id =
			(SELECT device_id FROM release_reminders WHERE id = $1)`, item.ID); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

var pushClient = &http.Client{Timeout: 9 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func (a *App) sendReminder(ctx context.Context, item reminder, data []byte) string {
	var subscription webpush.Subscription
	if json.Unmarshal(data, &subscription) != nil || !supportedPushEndpoint(subscription.Endpoint) {
		return "failed"
	}
	location, err := time.LoadLocation(item.Timezone)
	if err != nil {
		location = time.UTC
	}
	track := "Sub"
	if item.Track == "dub" {
		track = "English dub"
	}
	payload, err := json.Marshal(map[string]string{
		"title": item.Title,
		"body":  fmt.Sprintf("%s · Episode %d · %s", track, item.Episode, item.At.In(location).Format("Mon, Jan 2 at 3:04 PM MST")),
		"tag":   fmt.Sprintf("release-%d", item.ID),
	})
	if err != nil {
		return "failed"
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, &subscription, &webpush.Options{
		HTTPClient: pushClient, Subscriber: a.owner.email, VAPIDPublicKey: a.push.public,
		VAPIDPrivateKey: a.push.private, TTL: 1800, Topic: fmt.Sprintf("release-%d", item.ID),
	})
	if err != nil {
		return "pending"
	}
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return "sent"
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return "gone"
	}
	if resp.StatusCode == 429 || resp.StatusCode >= 500 {
		return "pending"
	}
	return "failed"
}
