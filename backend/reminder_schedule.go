package backend

import (
	"context"
	"log"
	"time"
)

func (a *App) runReminderSchedule(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		for _, track := range []string{"sub", "dub"} {
			if err := a.followSchedule(ctx, track); err != nil && ctx.Err() == nil {
				log.Printf("reminder timetable update: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// followSchedule moves pending timetable reminders when a release time changes.
func (a *App) followSchedule(ctx context.Context, track string) error {
	var wanted bool
	if err := a.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM release_reminders
		WHERE follow_schedule AND state = 'pending' AND track = $1)`, track).Scan(&wanted); err != nil || !wanted {
		return err
	}
	items, err := a.schedules.upcoming(ctx, track, time.Now())
	if err != nil {
		return err
	}
	for _, item := range items {
		if _, err := a.db.ExecContext(ctx, `UPDATE release_reminders r SET air_at = $4, next_attempt = $4, attempts = 0
			WHERE follow_schedule AND state = 'pending' AND title = $1 AND episode = $2 AND track = $3
			AND air_at <> $4 AND abs(extract(epoch FROM air_at - $4::timestamptz)) < 21 * 86400
			AND NOT EXISTS (SELECT 1 FROM release_reminders o WHERE o.device_id = r.device_id AND o.title = r.title
				AND o.episode = r.episode AND o.track = r.track AND o.air_at = $4)`,
			item.Title, item.Episode, track, item.At); err != nil {
			return err
		}
	}
	return nil
}
