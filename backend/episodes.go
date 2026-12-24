package backend

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
)

const maxEpisode = 1_000_000
const episodePageSize = 100

type episodeState struct {
	Sub     int  `json:"sub"`
	Dub     int  `json:"dub"`
	Skipped bool `json:"skipped"`
	Legacy  bool `json:"legacy"`
}

type episodeRow struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Filler *bool  `json:"filler"`
	Recap  bool   `json:"recap"`
	episodeState
}

func (a *App) episodes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	page := 1
	query := r.URL.Query()
	if query.Has("page") {
		var err error
		page, err = strconv.Atoi(query.Get("page"))
		if err != nil || page < 1 || page > maxEpisode/episodePageSize {
			problem(w, http.StatusBadRequest, "Invalid episode page.")
			return
		}
	}
	ctx := r.Context()
	item, err := scanEntry(a.db.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM watchlist WHERE id = $1`, id))
	if entryError(w, err) {
		return
	}
	base := item.progressBaseline()
	start, end := (page-1)*episodePageSize+1, page*episodePageSize
	if item.Anime.Episodes > 0 {
		end = min(end, item.Anime.Episodes)
	}
	states, err := a.db.QueryContext(ctx, `SELECT episode, sub, dub, skipped, legacy FROM episode_progress
		WHERE anime_id = $1 AND episode BETWEEN $2 AND $3`, id, start, end)
	if err != nil {
		internalError(w, err)
		return
	}
	saved := make(map[int]episodeState)
	for states.Next() {
		var number int
		var state episodeState
		if err := states.Scan(&number, &state.Sub, &state.Dub, &state.Skipped, &state.Legacy); err != nil {
			states.Close()
			internalError(w, err)
			return
		}
		saved[number] = state
	}
	states.Close()
	if err := states.Err(); err != nil {
		internalError(w, err)
		return
	}
	var catalogPage struct {
		Data []struct {
			Number int    `json:"mal_id"`
			Title  string `json:"title"`
			Filler *bool  `json:"filler"`
			Recap  bool   `json:"recap"`
		} `json:"data"`
	}
	if !item.Anime.Custom {
		err = a.catalog.get(ctx, "/anime/"+strconv.Itoa(id)+"/episodes?page="+strconv.Itoa(page), &catalogPage)
	}
	rows := make([]episodeRow, 0, episodePageSize)
	for number := start; number <= end; number++ {
		state, recorded := saved[number]
		if !recorded {
			state.Legacy = number <= base
		}
		rows = append(rows, episodeRow{Number: number, episodeState: state})
	}
	for _, metadata := range catalogPage.Data {
		if metadata.Number >= start && metadata.Number <= end {
			row := &rows[metadata.Number-start]
			row.Title, row.Filler, row.Recap = metadata.Title, metadata.Filler, metadata.Recap
		}
	}
	respond(w, http.StatusOK, struct {
		Entry             entry        `json:"entry"`
		Episodes          []episodeRow `json:"episodes"`
		HasNext           bool         `json:"hasNext"`
		MetadataAvailable bool         `json:"metadataAvailable"`
	}{item, rows, page < maxEpisode/episodePageSize && (item.Anime.Episodes == 0 || end < item.Anime.Episodes), err == nil && !item.Anime.Custom})
}

func (e entry) progressBaseline() int {
	if e.baseline != nil {
		return *e.baseline
	}
	return e.Progress
}

func entryError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, http.StatusNotFound, "Anime is not on your watchlist.")
	} else if err != nil {
		internalError(w, err)
	}
	return err != nil
}

func (a *App) setEpisode(w http.ResponseWriter, r *http.Request) {
	number, err := strconv.Atoi(r.PathValue("episode"))
	if err != nil || number < 1 || number > maxEpisode {
		problem(w, http.StatusBadRequest, "Invalid episode number.")
		return
	}
	var state episodeState
	if !decode(w, r, &state) {
		return
	}
	if state.Sub < 0 || state.Dub < 0 || state.Sub > 1000 || state.Dub > 1000 ||
		(state.Skipped && (state.Sub > 0 || state.Dub > 0 || state.Legacy)) {
		problem(w, http.StatusBadRequest, "Invalid episode state.")
		return
	}
	a.writeEpisode(w, r, number, state)
}

func (a *App) nextEpisode(w http.ResponseWriter, r *http.Request) {
	a.writeEpisode(w, r, 0, episodeState{})
}

func (a *App) writeEpisode(w http.ResponseWriter, r *http.Request, number int, state episodeState) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if entryError(w, err) {
		return
	}
	defer tx.Rollback()
	item, err := scanEntry(tx.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM watchlist WHERE id = $1 FOR UPDATE`, id))
	if entryError(w, err) {
		return
	}
	base := item.progressBaseline()
	limit := item.Anime.Episodes
	if limit == 0 {
		limit = min(maxEpisode, base+item.Progress+item.Skipped+1)
	}
	if number == 0 {
		err := tx.QueryRowContext(ctx, `SELECT n FROM generate_series(1, $3::int) n
			LEFT JOIN episode_progress ep ON ep.anime_id = $1 AND ep.episode = n
			WHERE NOT COALESCE(ep.skipped OR ep.legacy OR ep.sub > 0 OR ep.dub > 0, n <= $2)
			ORDER BY n LIMIT 1`, id, base, limit).Scan(&number)
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, http.StatusConflict, "All episodes are already watched or skipped.")
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		if item.Audio == "dub" {
			state.Dub = 1
		} else {
			state.Sub = 1
		}
	}
	if (item.Anime.Episodes > 0 && number > item.Anime.Episodes) || (state.Legacy && number > base) {
		problem(w, http.StatusBadRequest, "Episode state is outside the saved episode range.")
		return
	}
	updated, err := saveEpisode(ctx, tx, item, number, state)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, updated)
}

func saveEpisode(ctx context.Context, tx *sql.Tx, item entry, number int, state episodeState) (entry, error) {
	id, base := item.Anime.ID, item.progressBaseline()
	if _, err := tx.ExecContext(ctx, `INSERT INTO episode_progress (anime_id, episode, sub, dub, skipped, legacy)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (anime_id, episode) DO UPDATE
		SET sub = excluded.sub, dub = excluded.dub, skipped = excluded.skipped, legacy = excluded.legacy`,
		id, number, state.Sub, state.Dub, state.Skipped, state.Legacy); err != nil {
		return entry{}, err
	}
	var watched, skipped int
	err := tx.QueryRowContext(ctx, `SELECT $2::int + COALESCE(SUM(
		(legacy OR sub > 0 OR dub > 0)::int - (episode <= $2)::int), 0),
		COUNT(*) FILTER (WHERE skipped) FROM episode_progress WHERE anime_id = $1`, id, base).Scan(&watched, &skipped)
	if err != nil {
		return entry{}, err
	}
	status := item.Status
	if item.Anime.Episodes > 0 && watched+skipped == item.Anime.Episodes {
		status = "completed"
	} else if status == "completed" || (status == "planned" && watched+skipped > 0) {
		status = "watching"
	}
	return scanEntry(tx.QueryRowContext(ctx, `UPDATE watchlist SET episode_baseline = $2,
		progress = $3, skipped = $4, status = $5, updated_at = clock_timestamp()
		WHERE id = $1 RETURNING `+entryColumns, id, base, watched, skipped, status))
}

func (a *App) setAudio(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var input struct{ Audio string }
	if !decode(w, r, &input) {
		return
	}
	if input.Audio != "sub" && input.Audio != "dub" {
		problem(w, http.StatusBadRequest, "Choose Sub or Dub.")
		return
	}
	item, err := scanEntry(a.db.QueryRowContext(r.Context(), `UPDATE watchlist SET audio = $2
		WHERE id = $1 RETURNING `+entryColumns, id, input.Audio))
	if !entryError(w, err) {
		respond(w, http.StatusOK, item)
	}
}
