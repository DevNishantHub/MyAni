package backend

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type entry struct {
	Anime     anime     `json:"anime"`
	Status    string    `json:"status"`
	Progress  int       `json:"progress"`
	UpdatedAt string    `json:"updatedAt"`
	Audio     string    `json:"audio"`
	Skipped   int       `json:"skipped"`
	Tracking  bool      `json:"tracking"`
	Organizer organizer `json:"organizer"`
	baseline  *int
}

const entryColumns = `anime, status, progress, updated_at, audio, skipped, episode_baseline, organizer`

func scanEntry(row interface{ Scan(...any) error }) (entry, error) {
	var item entry
	var metadata, details []byte
	var updatedAt time.Time
	err := row.Scan(&metadata, &item.Status, &item.Progress, &updatedAt, &item.Audio, &item.Skipped, &item.baseline, &details)
	if err == nil {
		item.Tracking = item.baseline != nil
		item.UpdatedAt = updatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z")
		err = json.Unmarshal(metadata, &item.Anime)
		if err == nil {
			item.Organizer = organizer{Priority: "normal", Adaptation: "unknown", Moods: []string{}}
			err = json.Unmarshal(details, &item.Organizer)
		}
	}
	return item, err
}

func (a *App) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT `+entryColumns+` FROM watchlist ORDER BY updated_at DESC, id ASC`)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	items := []entry{}
	for rows.Next() {
		item, err := scanEntry(rows)
		if err != nil {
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

func (a *App) add(w http.ResponseWriter, r *http.Request) {
	var input struct{ ID int }
	if !decode(w, r, &input) {
		return
	}
	if input.ID < 1 || input.ID >= firstCustomAnime {
		problem(w, http.StatusBadRequest, "Invalid anime ID.")
		return
	}
	ctx := r.Context()
	existing, err := scanEntry(a.db.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM watchlist WHERE id = $1`, input.ID))
	if err == nil {
		respond(w, http.StatusOK, existing)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}
	var result struct{ Data catalogAnime }
	if err := a.catalog.get(ctx, "/anime/"+strconv.Itoa(input.ID), &result); err != nil {
		catalogProblem(w, err)
		return
	}
	item := result.Data.anime()
	if item.ID != input.ID || item.Title == "" {
		problem(w, http.StatusBadGateway, "The catalog returned an invalid anime record.")
		return
	}
	metadata, err := json.Marshal(item)
	if err != nil {
		internalError(w, err)
		return
	}
	// Return the saved row even if another request added the same title during the catalog lookup.
	saved, err := scanEntry(a.db.QueryRowContext(ctx, `INSERT INTO watchlist (id, anime, status, progress, updated_at, audio)
		VALUES ($1, $2, 'planned', 0, clock_timestamp(),
			COALESCE((SELECT preferences->>'audio' FROM owner_preferences WHERE owner_id = 1), 'sub'))
		ON CONFLICT(id) DO UPDATE SET id = excluded.id RETURNING `+entryColumns,
		input.ID, metadata))
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, saved)
}

func (a *App) addCustomAnimation(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title, Format, Source string
		Episodes              int
	}
	if !decode(w, r, &input) {
		return
	}
	input.Title, input.Source = strings.TrimSpace(input.Title), strings.TrimSpace(input.Source)
	if input.Title == "" || utf8.RuneCountInString(input.Title) > 300 || !validMediaURL(input.Source) ||
		input.Episodes < 0 || input.Episodes > maxEpisode || (input.Format != "Donghua" && input.Format != "Indie web animation") {
		problem(w, http.StatusBadRequest, "Choose a format and enter a valid title, episode count, and optional source link.")
		return
	}
	ctx := r.Context()
	var id int
	if err := a.db.QueryRowContext(ctx, `SELECT nextval('custom_anime_id')`).Scan(&id); err != nil {
		internalError(w, err)
		return
	}
	data, err := json.Marshal(anime{ID: id, Title: input.Title, Type: input.Format, Episodes: input.Episodes, Custom: true, Source: input.Source})
	if err != nil {
		internalError(w, err)
		return
	}
	saved, err := scanEntry(a.db.QueryRowContext(ctx, `INSERT INTO watchlist (id, anime, status, progress, updated_at, audio)
		VALUES ($1, $2, 'planned', 0, clock_timestamp(),
			COALESCE((SELECT preferences->>'audio' FROM owner_preferences WHERE owner_id = 1), 'sub'))
		RETURNING `+entryColumns, id, data))
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, saved)
}

func (a *App) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var input struct {
		Status    string
		Progress  *int
		Organizer *organizer
	}
	if !decode(w, r, &input) {
		return
	}
	switch input.Status {
	case "planned", "watching", "completed", "on_hold", "dropped":
	default:
		problem(w, http.StatusBadRequest, "Invalid watch status.")
		return
	}
	if input.Progress != nil && (*input.Progress < 0 || *input.Progress > maxEpisode) {
		problem(w, http.StatusBadRequest, "Enter a valid episode count.")
		return
	}
	if input.Organizer != nil {
		if err := input.Organizer.validate(); err != nil {
			problem(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	item, err := scanEntry(tx.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM watchlist WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, http.StatusNotFound, "Anime is not on your watchlist.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	// Logged episodes are history, so never invent views to satisfy a status change.
	if item.Tracking && input.Status == "completed" && item.Status != "completed" &&
		item.Anime.Episodes > 0 && item.Progress+item.Skipped < item.Anime.Episodes {
		problem(w, http.StatusBadRequest, "Log or skip the remaining episodes before marking this completed.")
		return
	}
	item.Status = input.Status
	if !item.Tracking && input.Progress != nil {
		item.Progress = *input.Progress
	}
	if !item.Tracking && item.Anime.Episodes > 0 {
		if item.Status == "completed" {
			item.Progress = item.Anime.Episodes
		}
		if item.Progress > item.Anime.Episodes {
			problem(w, http.StatusBadRequest, "Progress cannot exceed the total episode count.")
			return
		}
	}
	if input.Organizer != nil {
		item.Organizer = *input.Organizer
	}
	metadata, err := json.Marshal(item.Organizer)
	if err != nil {
		internalError(w, err)
		return
	}
	item, err = scanEntry(tx.QueryRowContext(ctx, `UPDATE watchlist SET status = $1, progress = $2, organizer = $4,
		updated_at = clock_timestamp() WHERE id = $3 RETURNING `+entryColumns, item.Status, item.Progress, id, metadata))
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, item)
}

func (a *App) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM watchlist WHERE id = $1`, id); err != nil {
		internalError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
