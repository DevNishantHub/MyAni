package backend

import (
	"context"
	"database/sql"
	"errors"

	webpush "github.com/SherClockHolmes/webpush-go"
)

func (a *App) setupFeatures(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `
		ALTER TABLE watchlist ADD COLUMN IF NOT EXISTS episode_baseline INTEGER;
		ALTER TABLE watchlist ADD COLUMN IF NOT EXISTS skipped INTEGER NOT NULL DEFAULT 0;
		ALTER TABLE watchlist ADD COLUMN IF NOT EXISTS audio TEXT NOT NULL DEFAULT 'sub' CHECK (audio IN ('sub','dub'));
		ALTER TABLE watchlist ADD COLUMN IF NOT EXISTS organizer JSONB NOT NULL DEFAULT '{}';
		CREATE TABLE IF NOT EXISTS owner_preferences (
			owner_id INTEGER PRIMARY KEY REFERENCES owner(id) ON DELETE CASCADE,
			preferences JSONB NOT NULL
		);
		CREATE TABLE IF NOT EXISTS profile_sharing (
			owner_id INTEGER PRIMARY KEY REFERENCES owner(id) ON DELETE CASCADE,
			settings JSONB NOT NULL,
			share_key TEXT UNIQUE
		);
		CREATE TABLE IF NOT EXISTS episode_progress (
			anime_id BIGINT NOT NULL REFERENCES watchlist(id) ON DELETE CASCADE,
			episode INTEGER NOT NULL CHECK (episode BETWEEN 1 AND 1000000),
			sub INTEGER NOT NULL CHECK (sub BETWEEN 0 AND 1000),
			dub INTEGER NOT NULL CHECK (dub BETWEEN 0 AND 1000),
			skipped BOOLEAN NOT NULL,
			legacy BOOLEAN NOT NULL,
			PRIMARY KEY (anime_id, episode),
			CHECK (NOT skipped OR (sub = 0 AND dub = 0 AND NOT legacy))
		);
		CREATE TABLE IF NOT EXISTS push_keys (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			private_key TEXT NOT NULL, public_key TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS push_devices (
			id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			endpoint TEXT NOT NULL UNIQUE,
			subscription JSONB NOT NULL
		);
		CREATE TABLE IF NOT EXISTS release_reminders (
			id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			device_id BIGINT NOT NULL REFERENCES push_devices(id) ON DELETE CASCADE,
			title TEXT NOT NULL, episode INTEGER NOT NULL,
			track TEXT NOT NULL CHECK (track IN ('sub','dub')),
			air_at TIMESTAMPTZ NOT NULL, timezone TEXT NOT NULL,
			next_attempt TIMESTAMPTZ NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','sent','failed')),
			UNIQUE (device_id, title, episode, track, air_at)
		);
		CREATE INDEX IF NOT EXISTS release_reminders_due ON release_reminders(next_attempt) WHERE state = 'pending';
		CREATE TABLE IF NOT EXISTS diary_titles (
			id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			medium TEXT NOT NULL CONSTRAINT diary_titles_supported_medium CHECK (medium IN ('anime','manga','novel','webnovel','webtoon','manhua','manhwa')),
			anime_id BIGINT UNIQUE,
			title TEXT NOT NULL,
			bookmarked BOOLEAN NOT NULL DEFAULT false,
			CHECK ((medium = 'anime') = (anime_id IS NOT NULL))
		);
		CREATE UNIQUE INDEX IF NOT EXISTS diary_reading_title ON diary_titles(medium, lower(title)) WHERE anime_id IS NULL;
		DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'diary_titles'::regclass AND conname = 'diary_titles_supported_medium') THEN
				ALTER TABLE diary_titles DROP CONSTRAINT IF EXISTS diary_titles_medium_check;
				ALTER TABLE diary_titles ADD CONSTRAINT diary_titles_supported_medium CHECK (medium IN ('anime','manga','novel','webnovel','webtoon','manhua','manhwa'));
			END IF;
		END $$;
		ALTER TABLE diary_titles ADD COLUMN IF NOT EXISTS chapters_read INTEGER NOT NULL DEFAULT 0 CHECK (chapters_read >= 0);
		ALTER TABLE diary_titles ADD COLUMN IF NOT EXISTS chapter_total INTEGER NOT NULL DEFAULT 0 CHECK (chapter_total >= 0);
		ALTER TABLE diary_titles ADD COLUMN IF NOT EXISTS reading_status TEXT NOT NULL DEFAULT 'planned' CHECK (reading_status IN ('planned','reading','completed','on_hold','dropped'));
		ALTER TABLE diary_titles ADD COLUMN IF NOT EXISTS source_url TEXT NOT NULL DEFAULT '';
		ALTER TABLE diary_titles ADD COLUMN IF NOT EXISTS cover_url TEXT NOT NULL DEFAULT '';
		ALTER TABLE diary_titles ADD COLUMN IF NOT EXISTS catalog_id BIGINT UNIQUE;
		CREATE SEQUENCE IF NOT EXISTS custom_anime_id AS BIGINT START WITH 1000000000;
		CREATE TABLE IF NOT EXISTS diary_entries (
			id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			title_id BIGINT NOT NULL REFERENCES diary_titles(id),
			watched_on DATE NOT NULL,
			notes TEXT NOT NULL,
			rating JSONB NOT NULL,
			score NUMERIC(4,2) CHECK (score BETWEEN 0 AND 10)
		);
		CREATE INDEX IF NOT EXISTS diary_title_date ON diary_entries(title_id, watched_on, id);
		CREATE TABLE IF NOT EXISTS sync_accounts (
			provider TEXT PRIMARY KEY CHECK (provider IN ('kitsu','bangumi','mal')),
			account TEXT NOT NULL,
			enabled BOOLEAN NOT NULL DEFAULT false,
			last_sync TIMESTAMPTZ,
			last_attempt TIMESTAMPTZ,
			last_error TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE IF NOT EXISTS sync_items (
			provider TEXT NOT NULL,
			account TEXT NOT NULL,
			external_id TEXT NOT NULL,
			item JSONB NOT NULL,
			updated_at TIMESTAMPTZ NOT NULL,
			PRIMARY KEY (provider, account, external_id)
		);
	`); err != nil {
		return err
	}
	err := tx.QueryRowContext(ctx, `SELECT private_key, public_key FROM push_keys WHERE id = 1`).
		Scan(&a.push.private, &a.push.public)
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO push_keys (id, private_key, public_key) VALUES (1, $1, $2)`, private, public); err != nil {
		return err
	}
	a.push = pushConfig{private: private, public: public}
	return nil
}
