package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var syncProviders = []string{"mal", "kitsu", "bangumi"}
var syncUsername = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,59}$`)

type syncAccount struct {
	Provider string     `json:"provider"`
	Account  string     `json:"account"`
	Enabled  bool       `json:"enabled"`
	Ready    bool       `json:"ready"`
	LastSync *time.Time `json:"lastSync"`
	Error    string     `json:"error"`
	Saved    int        `json:"saved"`
}

type externalItem struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Medium   string   `json:"medium"`
	Status   string   `json:"status"`
	Progress int      `json:"progress"`
	Total    int      `json:"total"`
	Score    *float64 `json:"score"`
	Notes    string   `json:"notes,omitempty"`
	URL      string   `json:"url"`
	MALID    int      `json:"malId,omitempty"`
}

func (a *App) syncStatus(w http.ResponseWriter, r *http.Request) {
	result := make([]syncAccount, 0, len(syncProviders))
	for _, provider := range syncProviders {
		item := syncAccount{Provider: provider, Ready: provider != "mal" || a.malToken != ""}
		err := a.db.QueryRowContext(r.Context(), `SELECT account, enabled, last_sync, last_error,
			(SELECT count(*) FROM sync_items i WHERE i.provider=s.provider AND i.account=s.account)
			FROM sync_accounts s WHERE provider = $1`, provider).Scan(&item.Account, &item.Enabled, &item.LastSync, &item.Error, &item.Saved)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			internalError(w, err)
			return
		}
		result = append(result, item)
	}
	respond(w, http.StatusOK, result)
}

func validSyncAccount(provider, name string) bool {
	switch provider {
	case "kitsu":
		id, err := strconv.Atoi(name)
		return err == nil && id > 0 && len(name) <= 12
	case "mal", "bangumi":
		return syncUsername.MatchString(name)
	}
	return false
}

func (a *App) configureSync(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	var input struct {
		Account string
		Enabled bool
	}
	if !decode(w, r, &input) {
		return
	}
	input.Account = strings.TrimSpace(input.Account)
	if !validSyncAccount(provider, input.Account) {
		problem(w, http.StatusBadRequest, "Enter the provider username or, for Kitsu, a numeric profile ID.")
		return
	}
	if input.Enabled && provider == "mal" && a.malToken == "" {
		problem(w, http.StatusConflict, "Set MYANI_MAL_TOKEN on the server before enabling MyAnimeList sync.")
		return
	}
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO sync_accounts(provider,account,enabled) VALUES($1,$2,$3)
		ON CONFLICT(provider) DO UPDATE SET account=excluded.account, enabled=excluded.enabled,
		last_sync=CASE WHEN sync_accounts.account=excluded.account THEN sync_accounts.last_sync END,
		last_attempt=CASE WHEN sync_accounts.account=excluded.account AND excluded.enabled=sync_accounts.enabled THEN sync_accounts.last_attempt END,
		last_error=''`, provider, input.Account, input.Enabled)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"saved": true})
}

var errSyncBusy = errors.New("a sync is already running")

// refreshSync answers quickly and lets large libraries finish in the background.
func (a *App) refreshSync(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	parent := a.worker
	if parent == nil {
		parent = context.Background()
	}
	type outcome struct {
		count int
		err   error
	}
	done := make(chan outcome, 1)
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		ctx, stop := context.WithTimeout(parent, syncTimeout)
		defer stop()
		count, err := a.pullSync(ctx, provider)
		done <- outcome{count, err}
	}()
	select {
	case result := <-done:
		switch {
		case errors.Is(result.err, errSyncBusy):
			problem(w, http.StatusConflict, "A library refresh is already running.")
		case errors.Is(result.err, sql.ErrNoRows):
			problem(w, http.StatusNotFound, "Enable this connection first.")
		case result.err != nil:
			problem(w, http.StatusBadGateway, "Could not refresh this library. Its last saved copy is still available.")
		default:
			respond(w, http.StatusOK, map[string]int{"received": result.count})
		}
	case <-time.After(12 * time.Second):
		respond(w, http.StatusAccepted, map[string]bool{"running": true})
	}
}

const syncTimeout = 10 * time.Minute

func (a *App) runSync(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		for _, provider := range syncProviders {
			if ctx.Err() != nil {
				return
			}
			var due bool
			err := a.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sync_accounts
				WHERE provider=$1 AND enabled AND (last_attempt IS NULL OR last_attempt < now()-interval '15 minutes'))`, provider).Scan(&due)
			if err == nil && due {
				run, stop := context.WithTimeout(ctx, syncTimeout)
				a.pullSync(run, provider)
				stop()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *App) pullSync(ctx context.Context, provider string) (int, error) {
	if !a.syncMu.TryLock() {
		return 0, errSyncBusy
	}
	defer a.syncMu.Unlock()
	var account string
	if err := a.db.QueryRowContext(ctx, `UPDATE sync_accounts SET last_attempt = clock_timestamp()
		WHERE provider=$1 AND enabled RETURNING account`, provider).Scan(&account); err != nil {
		return 0, err
	}
	items, err := a.fetchExternal(ctx, provider, account)
	if err == nil {
		err = a.saveSynced(ctx, provider, account, items)
	}
	if err != nil {
		// A timed-out upstream request still needs to leave a readable connection status.
		statusCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer stop()
		a.db.ExecContext(statusCtx, `UPDATE sync_accounts SET last_error=$3 WHERE provider=$1 AND account=$2 AND enabled`,
			provider, account, err.Error())
		return 0, err
	}
	return len(items), nil
}

func (a *App) saveSynced(ctx context.Context, provider, account string, items []externalItem) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.New("Could not save the remote collection.")
	}
	defer tx.Rollback()
	var current string
	if err := tx.QueryRowContext(ctx, `SELECT account FROM sync_accounts WHERE provider=$1 AND enabled FOR UPDATE`, provider).Scan(&current); err != nil || current != account {
		return errors.New("The connection changed during refresh.")
	}
	data, err := json.Marshal(items)
	if err != nil {
		return errors.New("The provider returned unreadable items.")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sync_items(provider,account,external_id,item,updated_at)
		SELECT $1,$2,value->>'id',value,now() FROM jsonb_array_elements($3::jsonb)
		ON CONFLICT (provider,account,external_id) DO UPDATE SET item=excluded.item,updated_at=excluded.updated_at`, provider, account, data); err != nil {
		return errors.New("Could not save the remote collection.")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sync_accounts SET last_sync=now(),last_error='' WHERE provider=$1`, provider); err != nil {
		return errors.New("Could not update the connection status.")
	}
	if err := tx.Commit(); err != nil {
		return errors.New("Could not finish saving the remote collection.")
	}
	return nil
}

func (a *App) syncedItems(w http.ResponseWriter, r *http.Request) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1000 {
			problem(w, http.StatusBadRequest, "Invalid library page.")
			return
		}
	}
	const size = 30
	rows, err := a.db.QueryContext(r.Context(), `SELECT i.item FROM sync_items i JOIN sync_accounts a
		ON a.provider=i.provider AND a.account=i.account WHERE i.provider=$1
		ORDER BY lower(i.item->>'title'), i.external_id LIMIT $2 OFFSET $3`, r.PathValue("provider"), size+1, (page-1)*size)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	items := []json.RawMessage{}
	for rows.Next() {
		var item json.RawMessage
		if err := rows.Scan(&item); err != nil {
			internalError(w, err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, struct {
		Items   []json.RawMessage `json:"items"`
		HasNext bool              `json:"hasNext"`
	}{items[:min(len(items), size)], len(items) > size})
}

func (a *App) copySyncedItem(w http.ResponseWriter, r *http.Request) {
	var input struct{ ID string }
	if !decode(w, r, &input) {
		return
	}
	ctx := r.Context()
	var data []byte
	err := a.db.QueryRowContext(ctx, `SELECT i.item FROM sync_items i JOIN sync_accounts s
		ON s.provider=i.provider AND s.account=i.account WHERE i.provider=$1 AND i.external_id=$2`,
		r.PathValue("provider"), input.ID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, http.StatusNotFound, "Synced title not found.")
		return
	}
	var item externalItem
	if err != nil || json.Unmarshal(data, &item) != nil || item.Title == "" || !validMediaURL(item.URL) {
		problem(w, http.StatusBadRequest, "This saved item could not be copied.")
		return
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(647721321)`); err != nil {
		internalError(w, err)
		return
	}
	var copied bool
	if item.Medium == "anime" {
		copied, err = copySyncedAnime(ctx, tx, item)
	} else if readingMedium(item.Medium) {
		copied, err = copySyncedReading(ctx, tx, item)
	} else {
		problem(w, http.StatusBadRequest, "This media type cannot be copied.")
		return
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"copied": copied})
}

func localStatus(status string) string {
	switch status {
	case "watching", "reading", "current":
		return "watching"
	case "completed", "on_hold", "dropped":
		return status
	default:
		return "planned"
	}
}

func copySyncedAnime(ctx context.Context, tx *sql.Tx, item externalItem) (bool, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM watchlist
		WHERE ($1 > 0 AND id=$1) OR ($2 <> '' AND anime->>'source'=$2))`, item.MALID, item.URL).Scan(&exists); err != nil || exists {
		return false, err
	}
	metadata := anime{ID: item.MALID, Title: item.Title, Episodes: max(0, item.Total), Source: item.URL}
	if metadata.ID < 1 || metadata.ID >= firstCustomAnime {
		metadata.Custom = true
		metadata.Type = "Imported animation"
		if err := tx.QueryRowContext(ctx, `SELECT nextval('custom_anime_id')`).Scan(&metadata.ID); err != nil {
			return false, err
		}
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		return false, err
	}
	progress := min(maxEpisode, max(0, item.Progress))
	if metadata.Episodes > 0 {
		progress = min(progress, metadata.Episodes)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO watchlist(id,anime,status,progress,updated_at,audio)
		VALUES($1,$2,$3,$4,clock_timestamp(),COALESCE((SELECT preferences->>'audio' FROM owner_preferences WHERE owner_id=1),'sub'))
		ON CONFLICT(id) DO NOTHING`, metadata.ID, data, localStatus(item.Status), progress)
	if err != nil {
		return false, err
	}
	inserted, err := result.RowsAffected()
	return inserted > 0, err
}

func copySyncedReading(ctx context.Context, tx *sql.Tx, item externalItem) (bool, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM diary_titles
		WHERE ($1 > 0 AND catalog_id=$1) OR ($2 <> '' AND source_url=$2))`, item.MALID, item.URL).Scan(&exists); err != nil || exists {
		return false, err
	}
	status := localStatus(item.Status)
	if status == "watching" {
		status = "reading"
	}
	progress, total := min(maxEpisode, max(0, item.Progress)), min(maxEpisode, max(0, item.Total))
	if total > 0 {
		progress = min(progress, total)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO diary_titles(medium,title,bookmarked,chapters_read,chapter_total,reading_status,source_url,catalog_id)
		VALUES($1,$2,true,$3,$4,$5,$6,NULLIF($7,0)) ON CONFLICT DO NOTHING`,
		item.Medium, item.Title, progress, total, status, item.URL, item.MALID)
	if err != nil {
		return false, err
	}
	inserted, err := result.RowsAffected()
	return inserted > 0, err
}
