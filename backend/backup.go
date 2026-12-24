package backend

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const backupLimit = 32 << 20

type backup struct {
	Version     int             `json:"version"`
	CreatedAt   time.Time       `json:"createdAt"`
	Watchlist   json.RawMessage `json:"watchlist"`
	Episodes    json.RawMessage `json:"episodes"`
	Titles      json.RawMessage `json:"titles"`
	Diary       json.RawMessage `json:"diary"`
	Preferences json.RawMessage `json:"preferences"`
	Profile     json.RawMessage `json:"profile"`
	Synced      json.RawMessage `json:"synced"`
	Connections json.RawMessage `json:"connections"`
	Reminders   json.RawMessage `json:"reminders"`
}

func (a *App) makeBackup(ctx context.Context) (backup, error) {
	data := backup{Version: 1, CreatedAt: time.Now().UTC()}
	err := a.db.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT jsonb_agg(to_jsonb(w) ORDER BY w.id) FROM watchlist w), '[]'),
		COALESCE((SELECT jsonb_agg(to_jsonb(e) ORDER BY e.anime_id, e.episode) FROM episode_progress e), '[]'),
		COALESCE((SELECT jsonb_agg(to_jsonb(t) ORDER BY t.id) FROM diary_titles t), '[]'),
		COALESCE((SELECT jsonb_agg(to_jsonb(d) ORDER BY d.id) FROM diary_entries d), '[]'),
		COALESCE((SELECT preferences FROM owner_preferences WHERE owner_id = 1), 'null'),
		COALESCE((SELECT settings - 'enabled' FROM profile_sharing WHERE owner_id = 1), 'null'),
		COALESCE((SELECT jsonb_agg(to_jsonb(s) ORDER BY s.provider, s.account, s.external_id) FROM sync_items s), '[]'),
		COALESCE((SELECT jsonb_agg(jsonb_build_object('provider',provider,'account',account,'last_sync',last_sync) ORDER BY provider) FROM sync_accounts), '[]'),
		COALESCE((SELECT jsonb_agg(to_jsonb(r) - 'device_id' - 'next_attempt' - 'attempts' ORDER BY r.id) FROM release_reminders r), '[]')`).
		Scan(&data.Watchlist, &data.Episodes, &data.Titles, &data.Diary, &data.Preferences, &data.Profile, &data.Synced, &data.Connections, &data.Reminders)
	return data, err
}

func (a *App) downloadBackup(w http.ResponseWriter, r *http.Request) {
	data, err := a.makeBackup(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="myani-backup-`+data.CreatedAt.Format(time.DateOnly)+`.json"`)
	respond(w, http.StatusOK, data)
}

func (a *App) runBackups(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := a.writeBackup(ctx); err != nil && ctx.Err() == nil {
			log.Printf("local backup: %v", err)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

func (a *App) writeBackup(ctx context.Context) error {
	a.backupMu.Lock()
	defer a.backupMu.Unlock()
	data, err := a.makeBackup(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.backupDir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(a.backupDir, ".backup-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	name := filepath.Join(a.backupDir, "myani-backup-"+data.CreatedAt.Format(time.DateOnly))
	// The first copy of each day is never overwritten, so a later mistake cannot replace it.
	if err := os.Link(file.Name(), name+"-first.json"); err != nil && !errors.Is(err, os.ErrExist) {
		log.Printf("keep first daily backup: %v", err)
	}
	if err := os.Rename(file.Name(), name+".json"); err != nil {
		return err
	}
	return pruneBackups(a.backupDir, data.CreatedAt.AddDate(0, 0, -30))
}

func pruneBackups(dir string, cutoff time.Time) error {
	files, err := filepath.Glob(filepath.Join(dir, "myani-backup-*.json"))
	if err != nil {
		return err
	}
	for _, file := range files {
		date := strings.TrimPrefix(filepath.Base(file), "myani-backup-")
		if len(date) < len(time.DateOnly) {
			continue
		}
		day, err := time.Parse(time.DateOnly, date[:len(time.DateOnly)])
		if err == nil && day.Before(cutoff) {
			if err := os.Remove(file); err != nil {
				return err
			}
		}
	}
	return nil
}

var errLibraryNotEmpty = errors.New("restore requires an empty library")

func (a *App) restoreBackup(w http.ResponseWriter, r *http.Request) {
	var data backup
	// Large files on slow links need more time than the server-wide limits.
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(5 * time.Minute))
	_ = controller.SetWriteDeadline(time.Now().Add(6 * time.Minute))
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, backupLimit))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&data) != nil || decoder.Decode(new(any)) != io.EOF || data.Version != 1 {
		problem(w, http.StatusBadRequest, "Choose a valid MyAni version 1 backup file up to 32 MB.")
		return
	}
	err := a.importBackup(r.Context(), data)
	if errors.Is(err, errLibraryNotEmpty) {
		problem(w, http.StatusConflict, "Restore to an empty MyAni library. Existing titles and entries have been kept.")
		return
	}
	if err != nil {
		problem(w, http.StatusBadRequest, "The backup could not be restored. No changes were saved.")
		return
	}
	respond(w, http.StatusOK, map[string]bool{"restored": true})
}

func (a *App) importBackup(ctx context.Context, data backup) error {
	for _, raw := range []json.RawMessage{data.Watchlist, data.Episodes, data.Titles, data.Diary, data.Synced, data.Connections} {
		if len(raw) == 0 || raw[0] != '[' {
			return errors.New("missing backup records")
		}
	}
	if err := validateRecords(data); err != nil {
		return err
	}
	prefs := defaultPreferences()
	if err := json.Unmarshal(data.Preferences, &prefs); err != nil {
		return err
	}
	if err := prefs.validate(); err != nil {
		return err
	}
	if prefs.Rubrics == nil {
		prefs.Rubrics = []rubric{}
	}
	profile := defaultProfile()
	if err := json.Unmarshal(data.Profile, &profile); err != nil {
		return err
	}
	profile.Enabled = false
	if err := profile.validate(); err != nil {
		return err
	}
	preferencesJSON, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE sync_accounts IN EXCLUSIVE MODE`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `LOCK TABLE watchlist, episode_progress, diary_titles, diary_entries, sync_items IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	var occupied bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM watchlist) OR EXISTS (SELECT FROM diary_titles) OR EXISTS (SELECT FROM sync_items)`).Scan(&occupied); err != nil {
		return err
	}
	if occupied {
		return errLibraryNotEmpty
	}
	for _, insertion := range []struct {
		query string
		data  json.RawMessage
	}{
		{`INSERT INTO watchlist SELECT * FROM jsonb_populate_recordset(NULL::watchlist, $1::jsonb)`, data.Watchlist},
		{`INSERT INTO episode_progress SELECT * FROM jsonb_populate_recordset(NULL::episode_progress, $1::jsonb)`, data.Episodes},
		{`INSERT INTO diary_titles OVERRIDING SYSTEM VALUE SELECT * FROM jsonb_populate_recordset(NULL::diary_titles, $1::jsonb)`, data.Titles},
		{`INSERT INTO diary_entries OVERRIDING SYSTEM VALUE SELECT * FROM jsonb_populate_recordset(NULL::diary_entries, $1::jsonb)`, data.Diary},
		{`INSERT INTO sync_items SELECT * FROM jsonb_populate_recordset(NULL::sync_items, $1::jsonb)`, data.Synced},
		{`INSERT INTO sync_accounts(provider,account,enabled,last_sync,last_error)
			SELECT provider,account,false,last_sync,'' FROM jsonb_to_recordset($1::jsonb) AS x(provider text,account text,last_sync timestamptz)
			ON CONFLICT(provider) DO UPDATE SET account=excluded.account,enabled=false,last_sync=excluded.last_sync,last_attempt=NULL,last_error=''`, data.Connections},
		{`INSERT INTO owner_preferences(owner_id,preferences) VALUES (1,$1)
			ON CONFLICT(owner_id) DO UPDATE SET preferences=excluded.preferences`, preferencesJSON},
		{`INSERT INTO profile_sharing(owner_id,settings) VALUES (1,$1)
			ON CONFLICT(owner_id) DO UPDATE SET settings=excluded.settings, share_key=NULL`, profileJSON},
	} {
		if _, err := tx.ExecContext(ctx, insertion.query, insertion.data); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `SELECT
		setval(pg_get_serial_sequence('diary_titles','id'),COALESCE((SELECT max(id) FROM diary_titles),1),EXISTS (SELECT FROM diary_titles)),
		setval(pg_get_serial_sequence('diary_entries','id'),COALESCE((SELECT max(id) FROM diary_entries),1),EXISTS (SELECT FROM diary_entries)),
		setval('custom_anime_id',GREATEST(999999999,COALESCE((SELECT max(id) FROM watchlist),0)),true)`); err != nil {
		return err
	}
	return tx.Commit()
}
