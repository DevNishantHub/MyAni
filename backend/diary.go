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

type diaryTitle struct {
	ID         int    `json:"id"`
	AnimeID    *int   `json:"animeId,omitempty"`
	Medium     string `json:"medium"`
	Title      string `json:"title"`
	Bookmarked bool   `json:"bookmarked"`
	Chapters   int    `json:"chapters"`
	Total      int    `json:"totalChapters"`
	Status     string `json:"status"`
	Source     string `json:"source"`
	Cover      string `json:"cover"`
}

const diaryTitleColumns = `id, anime_id, medium, title, bookmarked, chapters_read, chapter_total, reading_status, source_url, cover_url`

func scanDiaryTitle(row interface{ Scan(...any) error }) (diaryTitle, error) {
	var title diaryTitle
	err := row.Scan(&title.ID, &title.AnimeID, &title.Medium, &title.Title, &title.Bookmarked, &title.Chapters,
		&title.Total, &title.Status, &title.Source, &title.Cover)
	return title, err
}

type diaryEntry struct {
	ID       int        `json:"id"`
	Title    diaryTitle `json:"title"`
	Date     string     `json:"date"`
	Notes    string     `json:"notes"`
	Rating   rating     `json:"rating"`
	Score    *float64   `json:"score"`
	Previous *float64   `json:"previous"`
	Number   int        `json:"number"`
}

func (a *App) listDiaryTitles(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT `+diaryTitleColumns+` FROM diary_titles ORDER BY lower(title), id`)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	titles := []diaryTitle{}
	for rows.Next() {
		title, err := scanDiaryTitle(rows)
		if err != nil {
			internalError(w, err)
			return
		}
		titles = append(titles, title)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, titles)
}

func (a *App) addReadingTitle(w http.ResponseWriter, r *http.Request) {
	var input struct{ Medium, Title, Source string }
	if !decode(w, r, &input) {
		return
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Source = strings.TrimSpace(input.Source)
	if !readingMedium(input.Medium) || input.Title == "" || utf8.RuneCountInString(input.Title) > 300 || !validMediaURL(input.Source) {
		problem(w, http.StatusBadRequest, "Choose a reading medium, enter a title, and use an HTTP(S) source link if provided.")
		return
	}
	title, err := scanDiaryTitle(a.db.QueryRowContext(r.Context(), `INSERT INTO diary_titles (medium,title,bookmarked,source_url) VALUES ($1,$2,true,$3)
		ON CONFLICT (medium, lower(title)) WHERE anime_id IS NULL DO UPDATE SET bookmarked = true,
		source_url = CASE WHEN excluded.source_url <> '' THEN excluded.source_url ELSE diary_titles.source_url END
		RETURNING `+diaryTitleColumns, input.Medium, input.Title, input.Source))
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, title)
}

func (a *App) removeReadingBookmark(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `UPDATE diary_titles SET bookmarked = false WHERE id = $1 AND anime_id IS NULL`, id); err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const diaryPageSize = 50

func (a *App) listDiary(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	medium := query.Get("medium")
	if medium != "" && medium != "anime" && !readingMedium(medium) {
		problem(w, http.StatusBadRequest, "Unknown diary medium.")
		return
	}
	page := 1
	if raw := query.Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 10000 {
			problem(w, http.StatusBadRequest, "Invalid diary page.")
			return
		}
	}
	search := strings.TrimSpace(query.Get("q"))
	length := utf8.RuneCountInString(search)
	if length > 0 && length < 3 {
		problem(w, http.StatusBadRequest, "Enter at least 3 characters to search.")
		return
	}
	if length > 300 {
		problem(w, http.StatusBadRequest, "Diary search can have up to 300 characters.")
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `WITH history AS (
		SELECT e.*, t.anime_id, t.medium, t.title,
			ROW_NUMBER() OVER (PARTITION BY e.title_id ORDER BY e.watched_on, e.id) AS number
		FROM diary_entries e JOIN diary_titles t ON t.id = e.title_id
		WHERE ($1 = '' OR t.medium = $1) AND ($2 = '' OR strpos(lower(t.title), lower($2)) > 0)
		ORDER BY e.watched_on DESC, e.id DESC LIMIT $3 OFFSET $4
	)
	SELECT h.id, h.title_id, h.anime_id, h.medium, h.title, to_char(h.watched_on, 'YYYY-MM-DD'),
		h.notes, h.rating, h.score, h.number, prior.score
	FROM history h LEFT JOIN LATERAL (
		SELECT e.score FROM diary_entries e WHERE e.title_id = h.title_id AND e.score IS NOT NULL
			AND (e.watched_on, e.id) < (h.watched_on, h.id) ORDER BY e.watched_on DESC, e.id DESC LIMIT 1
	) prior ON true ORDER BY h.watched_on DESC, h.id DESC`, medium, search, diaryPageSize+1, (page-1)*diaryPageSize)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	entries := []diaryEntry{}
	for rows.Next() {
		var item diaryEntry
		var data []byte
		err := rows.Scan(&item.ID, &item.Title.ID, &item.Title.AnimeID, &item.Title.Medium, &item.Title.Title,
			&item.Date, &item.Notes, &data, &item.Score, &item.Number, &item.Previous)
		if err == nil {
			err = json.Unmarshal(data, &item.Rating)
		}
		if err != nil {
			internalError(w, err)
			return
		}
		entries = append(entries, item)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, struct {
		Items   []diaryEntry `json:"items"`
		HasNext bool         `json:"hasNext"`
	}{entries[:min(len(entries), diaryPageSize)], len(entries) > diaryPageSize})
}

func (a *App) saveDiary(w http.ResponseWriter, r *http.Request) {
	var input struct {
		TitleID int
		AnimeID int
		Date    string
		Notes   string
		Rating  rating
	}
	if !decode(w, r, &input) {
		return
	}
	date, err := time.Parse(time.DateOnly, input.Date)
	if err != nil || date.Year() < 1900 || date.After(time.Now().UTC().Truncate(24*time.Hour).Add(24*time.Hour)) || utf8.RuneCountInString(input.Notes) > 2000 {
		problem(w, http.StatusBadRequest, "Choose a valid date and use up to 2,000 characters for notes.")
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	var id, titleID int
	var medium string
	if r.Method == http.MethodPut {
		var ok bool
		id, ok = pathID(w, r)
		if !ok {
			return
		}
		err = tx.QueryRowContext(ctx, `SELECT t.id, t.medium FROM diary_entries e JOIN diary_titles t ON e.title_id = t.id
			WHERE e.id = $1 FOR UPDATE OF e`, id).Scan(&titleID, &medium)
	} else if input.TitleID > 0 && input.AnimeID == 0 {
		err = tx.QueryRowContext(ctx, `SELECT id, medium FROM diary_titles WHERE id = $1`, input.TitleID).Scan(&titleID, &medium)
	} else if input.AnimeID > 0 && input.TitleID == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO diary_titles(medium, anime_id, title)
			SELECT 'anime', id, anime->>'title' FROM watchlist WHERE id = $1
			ON CONFLICT (anime_id) DO UPDATE SET title = excluded.title RETURNING id, medium`, input.AnimeID).Scan(&titleID, &medium)
	} else {
		problem(w, http.StatusBadRequest, "Choose a title for the diary entry.")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, http.StatusNotFound, "Diary title or entry not found.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	score, err := input.Rating.score(medium)
	if err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := json.Marshal(input.Rating)
	if err != nil {
		internalError(w, err)
		return
	}
	if r.Method == http.MethodPut {
		_, err = tx.ExecContext(ctx, `UPDATE diary_entries SET watched_on = $2, notes = $3, rating = $4, score = $5 WHERE id = $1`,
			id, date, strings.TrimSpace(input.Notes), data, score)
	} else {
		err = tx.QueryRowContext(ctx, `INSERT INTO diary_entries(title_id,watched_on,notes,rating,score)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, titleID, date, strings.TrimSpace(input.Notes), data, score).Scan(&id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int{"id": id})
}

func (a *App) removeDiary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `DELETE FROM diary_entries WHERE id = $1`, id); err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
