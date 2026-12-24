package backend

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const firstCustomAnime = 1_000_000_000

func validMediaURL(value string) bool {
	if value == "" {
		return true
	}
	parsed, err := url.Parse(value)
	return err == nil && len(value) <= 1000 && parsed.Hostname() != "" && parsed.User == nil &&
		(parsed.Scheme == "https" || parsed.Scheme == "http")
}

func readingMedium(medium string) bool {
	switch medium {
	case "manga", "novel", "webnovel", "webtoon", "manhua", "manhwa":
		return true
	}
	return false
}

type readingResult struct {
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Cover    string `json:"cover"`
	Format   string `json:"format"`
	Medium   string `json:"medium"`
	Chapters int    `json:"chapters"`
}

func (item catalogAnime) reading() readingResult {
	metadata := item.anime()
	medium := "manga"
	switch strings.ToLower(item.Type) {
	case "manhua", "manhwa":
		medium = strings.ToLower(item.Type)
	case "novel", "light novel":
		medium = "novel"
	}
	return readingResult{item.ID, metadata.Title, metadata.Image, item.Type, medium, item.Chapters}
}

func (a *App) searchReading(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	title := strings.TrimSpace(query.Get("q"))
	length := utf8.RuneCountInString(title)
	if length > 0 && length < 3 {
		problem(w, http.StatusBadRequest, "Enter at least 3 characters to search.")
		return
	}
	if length > 300 {
		problem(w, http.StatusBadRequest, "Search must be 300 characters or fewer.")
		return
	}
	page := 1
	if raw := query.Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 20000 {
			problem(w, http.StatusBadRequest, "Invalid page number.")
			return
		}
	}
	params := url.Values{"page": {strconv.Itoa(page)}, "limit": {"15"}, "sfw": {"true"}}
	if title != "" {
		params.Set("q", title)
	} else {
		params.Set("order_by", "members")
		params.Set("sort", "desc")
	}
	switch format := query.Get("type"); format {
	case "":
	case "manga", "manhua", "manhwa", "lightnovel", "novel":
		params.Set("type", format)
	default:
		problem(w, http.StatusBadRequest, "Unknown reading format.")
		return
	}
	var result struct {
		Data       []catalogAnime `json:"data"`
		Pagination struct {
			HasNext bool `json:"has_next_page"`
		} `json:"pagination"`
	}
	if err := a.catalog.get(r.Context(), "/manga?"+params.Encode(), &result); err != nil {
		catalogProblem(w, err)
		return
	}
	items := make([]readingResult, 0, len(result.Data))
	for _, item := range result.Data {
		items = append(items, item.reading())
	}
	respond(w, http.StatusOK, struct {
		Items   []readingResult `json:"items"`
		HasNext bool            `json:"hasNext"`
	}{items, result.Pagination.HasNext})
}

func (a *App) saveCatalogReading(w http.ResponseWriter, r *http.Request) {
	var input struct{ ID int }
	if !decode(w, r, &input) {
		return
	}
	if input.ID < 1 {
		problem(w, http.StatusBadRequest, "Invalid reading catalog ID.")
		return
	}
	ctx := r.Context()
	item, err := scanDiaryTitle(a.db.QueryRowContext(ctx, `UPDATE diary_titles SET bookmarked = true
		WHERE catalog_id = $1 RETURNING `+diaryTitleColumns, input.ID))
	if err == nil {
		respond(w, http.StatusOK, item)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}
	id := strconv.Itoa(input.ID)
	var data struct{ Data catalogAnime }
	if err := a.catalog.get(ctx, "/manga/"+id+"?sfw=true", &data); err != nil {
		catalogProblem(w, err)
		return
	}
	source := data.Data.reading()
	if source.ID != input.ID || source.Title == "" {
		problem(w, http.StatusBadGateway, "The catalog returned an invalid reading title.")
		return
	}
	// A different catalog work with the same name gets its own shelf entry.
	var taken bool
	if err := a.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM diary_titles WHERE anime_id IS NULL
		AND medium = $1 AND lower(title) = lower($2) AND catalog_id <> $3)`, source.Medium, source.Title, input.ID).Scan(&taken); err != nil {
		internalError(w, err)
		return
	}
	if taken {
		source.Title += " (MAL " + id + ")"
	}
	item, err = scanDiaryTitle(a.db.QueryRowContext(ctx, `INSERT INTO diary_titles
		(medium, title, bookmarked, chapter_total, source_url, cover_url, catalog_id)
		VALUES ($1,$2,true,$3,$4,$5,$6) ON CONFLICT (medium, lower(title)) WHERE anime_id IS NULL DO UPDATE
		SET bookmarked = true, catalog_id = COALESCE(diary_titles.catalog_id, excluded.catalog_id),
		chapter_total = GREATEST(diary_titles.chapter_total, excluded.chapter_total),
		cover_url = CASE WHEN diary_titles.cover_url = '' THEN excluded.cover_url ELSE diary_titles.cover_url END,
		source_url = CASE WHEN diary_titles.source_url = '' THEN excluded.source_url ELSE diary_titles.source_url END
		RETURNING `+diaryTitleColumns, source.Medium, source.Title, source.Chapters, "https://myanimelist.net/manga/"+id, source.Cover, input.ID))
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, item)
}

func (a *App) updateReading(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var input struct {
		Chapters, TotalChapters int
		Status, Source          string
	}
	if !decode(w, r, &input) {
		return
	}
	switch input.Status {
	case "planned", "reading", "completed", "on_hold", "dropped":
	default:
		problem(w, http.StatusBadRequest, "Choose a reading status.")
		return
	}
	input.Source = strings.TrimSpace(input.Source)
	if input.Chapters < 0 || input.TotalChapters < 0 || input.Chapters > maxEpisode || input.TotalChapters > maxEpisode ||
		(input.TotalChapters > 0 && input.Chapters > input.TotalChapters) || !validMediaURL(input.Source) {
		problem(w, http.StatusBadRequest, "Use a valid chapter count and an HTTP(S) source link if provided.")
		return
	}
	item, err := scanDiaryTitle(a.db.QueryRowContext(r.Context(), `UPDATE diary_titles
		SET chapters_read=$2, chapter_total=$3, reading_status=$4, source_url=$5 WHERE id=$1 AND anime_id IS NULL
		RETURNING `+diaryTitleColumns, id, input.Chapters, input.TotalChapters, input.Status, input.Source))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, http.StatusNotFound, "Reading title not found.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, item)
}
