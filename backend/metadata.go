package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"time"
)

func (a *App) runMetadata(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := a.refreshMetadata(ctx); err != nil && ctx.Err() == nil {
			log.Printf("anime details refresh: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// refreshMetadata updates one stale title per call to stay within catalog rate limits.
func (a *App) refreshMetadata(ctx context.Context) error {
	var id int
	err := a.db.QueryRowContext(ctx, `UPDATE watchlist SET metadata_checked_at = now() WHERE id = (
		SELECT id FROM watchlist WHERE id < $1 AND (metadata_checked_at IS NULL OR metadata_checked_at < now() -
			CASE WHEN anime->>'episodes' = '0' THEN interval '1 day' ELSE interval '7 days' END)
		ORDER BY metadata_checked_at NULLS FIRST LIMIT 1) RETURNING id`, firstCustomAnime).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var result struct{ Data catalogAnime }
	if err := a.catalog.get(ctx, "/anime/"+strconv.Itoa(id), &result); err != nil {
		return err
	}
	fresh := result.Data.anime()
	if fresh.ID != id || fresh.Title == "" {
		return nil
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	item, err := scanEntry(tx.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM watchlist WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var highest int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(episode), 0) FROM episode_progress WHERE anime_id = $1`, id).Scan(&highest); err != nil {
		return err
	}
	// Keep the saved total if the new one is unknown or would cut off logged progress.
	if fresh.Episodes == 0 || fresh.Episodes < max(highest, item.Progress+item.Skipped, item.progressBaseline()) {
		fresh.Episodes = item.Anime.Episodes
	}
	if fresh.Image == "" {
		fresh.Image = item.Anime.Image
	}
	fresh.Source = item.Anime.Source
	data, err := json.Marshal(fresh)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE watchlist SET anime = $2 WHERE id = $1`, id, data); err != nil {
		return err
	}
	return tx.Commit()
}
