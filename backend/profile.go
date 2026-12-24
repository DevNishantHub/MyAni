package backend

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

type profileBlock struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Visible bool   `json:"visible"`
}

type profileSettings struct {
	Enabled      bool           `json:"enabled"`
	Bio          string         `json:"bio"`
	Layout       string         `json:"layout"`
	Blocks       []profileBlock `json:"blocks"`
	Statuses     []string       `json:"statuses"`
	ShowProgress bool           `json:"showProgress"`
	ShowRatings  bool           `json:"showRatings"`
	ShowDates    bool           `json:"showDates"`
}

var profileStatuses = []string{"planned", "watching", "completed", "on_hold", "dropped"}
var profileKinds = []string{"watchlist", "diary", "reading", "activity"}

func defaultProfile() profileSettings {
	return profileSettings{Layout: "stack", Statuses: []string{"watching", "completed"}, Blocks: []profileBlock{
		{"watchlist", "Watchlist", true}, {"diary", "Recent diary", false},
		{"reading", "Reading bookmarks", false}, {"activity", "Activity", false},
	}}
}

type profileConfig struct {
	Settings profileSettings `json:"settings"`
	Key      string          `json:"key,omitempty"`
}

func loadProfile(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (profileConfig, error) {
	result := profileConfig{Settings: defaultProfile()}
	var raw []byte
	var key sql.NullString
	err := db.QueryRowContext(ctx, `SELECT settings, share_key FROM profile_sharing WHERE owner_id = 1`).Scan(&raw, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &result.Settings)
		result.Key = key.String
	}
	return result, err
}

func (a *App) getProfile(w http.ResponseWriter, r *http.Request) {
	config, err := loadProfile(r.Context(), a.db)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, config)
}

func (settings *profileSettings) validate() error {
	settings.Bio = strings.TrimSpace(settings.Bio)
	if utf8.RuneCountInString(settings.Bio) > 500 || !slices.Contains([]string{"stack", "grid"}, settings.Layout) {
		return errors.New("Choose a layout and keep the profile bio under 500 characters.")
	}
	if len(settings.Blocks) != len(profileKinds) || len(settings.Statuses) > len(profileStatuses) {
		return errors.New("Invalid profile sections or watchlist statuses.")
	}
	blocks := make(map[string]bool)
	for i := range settings.Blocks {
		block := &settings.Blocks[i]
		block.Title = strings.TrimSpace(block.Title)
		if !slices.Contains(profileKinds, block.Kind) || blocks[block.Kind] || block.Title == "" || utf8.RuneCountInString(block.Title) > 50 {
			return errors.New("Give each profile section a distinct position and a title of up to 50 characters.")
		}
		blocks[block.Kind] = true
	}
	statuses := make(map[string]bool)
	for _, status := range settings.Statuses {
		if !slices.Contains(profileStatuses, status) || statuses[status] {
			return errors.New("Choose valid, nonduplicate watchlist statuses.")
		}
		statuses[status] = true
	}
	if settings.Statuses == nil {
		settings.Statuses = []string{}
	}
	return nil
}

func (a *App) saveProfile(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Settings profileSettings
		Rotate   bool
	}
	if !decode(w, r, &input) {
		return
	}
	if err := input.Settings.validate(); err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := json.Marshal(input.Settings)
	if err != nil {
		internalError(w, err)
		return
	}
	var key sql.NullString
	err = a.db.QueryRowContext(r.Context(), `INSERT INTO profile_sharing (owner_id, settings, share_key)
		VALUES (1, $1, CASE WHEN $2::boolean THEN $3::text ELSE NULL END)
		ON CONFLICT (owner_id) DO UPDATE SET settings = excluded.settings,
		share_key = CASE WHEN NOT $2 THEN NULL WHEN $4 THEN $3 ELSE COALESCE(profile_sharing.share_key, $3) END
		RETURNING share_key`, data, input.Settings.Enabled, rand.Text(), input.Rotate).Scan(&key)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, profileConfig{input.Settings, key.String})
}

type publicBlock struct {
	Kind  string          `json:"kind"`
	Title string          `json:"title"`
	Items json.RawMessage `json:"items"`
}

type publicProfile struct {
	Name   string        `json:"name"`
	Bio    string        `json:"bio"`
	Layout string        `json:"layout"`
	Blocks []publicBlock `json:"blocks"`
}

func (a *App) previewProfile(w http.ResponseWriter, r *http.Request) {
	a.renderProfile(w, r, false)
}

func (a *App) sharedProfile(w http.ResponseWriter, r *http.Request) {
	a.renderProfile(w, r, true)
}

func (a *App) renderProfile(w http.ResponseWriter, r *http.Request, shared bool) {
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	config, err := loadProfile(ctx, tx)
	if err != nil {
		internalError(w, err)
		return
	}
	if shared && (!config.Settings.Enabled || config.Key == "" || config.Key != r.PathValue("key")) {
		problem(w, http.StatusNotFound, "This profile link is unavailable.")
		return
	}
	settings := config.Settings
	if !shared && r.Method == http.MethodPost {
		if !decode(w, r, &settings) {
			return
		}
		if err := settings.validate(); err != nil {
			problem(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	result := publicProfile{Layout: settings.Layout, Bio: settings.Bio, Blocks: []publicBlock{}}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT NULLIF(preferences->>'displayName','') FROM owner_preferences WHERE owner_id = 1),'MyAni profile')`).Scan(&result.Name)
	if err != nil {
		internalError(w, err)
		return
	}
	for _, block := range settings.Blocks {
		if !block.Visible || (block.Kind == "activity" && !settings.ShowDates) {
			continue
		}
		row := profileRows(ctx, tx, block.Kind, settings)
		var items json.RawMessage
		if err := row.Scan(&items); err != nil {
			internalError(w, err)
			return
		}
		result.Blocks = append(result.Blocks, publicBlock{block.Kind, block.Title, items})
	}
	respond(w, http.StatusOK, result)
}

func profileRows(ctx context.Context, tx *sql.Tx, kind string, settings profileSettings) *sql.Row {
	const eligibleDiary = `FROM diary_entries e JOIN diary_titles t ON t.id = e.title_id
		WHERE (t.medium <> 'anime' AND CASE t.reading_status WHEN 'reading' THEN 'watching' ELSE t.reading_status END = ANY($1::text[]))
		OR EXISTS (SELECT 1 FROM watchlist w WHERE w.id = t.anime_id AND w.status = ANY($1::text[]))`
	switch kind {
	case "watchlist":
		return tx.QueryRowContext(ctx, `SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(to_jsonb(x))), '[]') FROM (
			SELECT anime->>'title' AS title, status, CASE WHEN $2::boolean THEN progress END AS progress
			FROM (SELECT *, row_number() OVER (PARTITION BY status ORDER BY updated_at DESC, id) AS position
				FROM watchlist WHERE status = ANY($1::text[])) w WHERE position <= 24 ORDER BY status, position
		) x`, settings.Statuses, settings.ShowProgress)
	case "diary":
		return tx.QueryRowContext(ctx, `SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(to_jsonb(x))), '[]') FROM (
			SELECT t.title, t.medium, CASE WHEN $2::boolean THEN to_char(e.watched_on,'YYYY-MM-DD') END AS date,
			CASE WHEN $3::boolean THEN e.score END AS score `+eligibleDiary+` ORDER BY e.watched_on DESC, e.id DESC LIMIT 12
		) x`, settings.Statuses, settings.ShowDates, settings.ShowRatings)
	case "activity":
		return tx.QueryRowContext(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(x)), '[]') FROM (
			SELECT to_char(e.watched_on,'YYYY-MM-DD') AS date, count(*) AS count `+eligibleDiary+`
			GROUP BY e.watched_on ORDER BY e.watched_on DESC LIMIT 14
		) x`, settings.Statuses)
	default:
		return tx.QueryRowContext(ctx, `SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(to_jsonb(x))), '[]') FROM (
			SELECT title, medium, CASE WHEN $1::boolean THEN chapters_read END AS progress
			FROM diary_titles WHERE bookmarked ORDER BY lower(title), id LIMIT 24
		) x`, settings.ShowProgress)
	}
}
