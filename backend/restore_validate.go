package backend

import (
	"encoding/json"
	"errors"
)

// validateRecords applies the same text and link rules to restored rows as to new ones.
func validateRecords(data backup) error {
	invalid := errors.New("invalid backup record")
	var watchlist []struct {
		ID        int
		Anime     anime
		Organizer json.RawMessage
	}
	if err := json.Unmarshal(data.Watchlist, &watchlist); err != nil {
		return err
	}
	for _, row := range watchlist {
		if row.ID < 1 || row.Anime.ID != row.ID || row.Anime.Title == "" || row.Anime.Episodes < 0 ||
			!validMediaURL(row.Anime.Image) || !validMediaURL(row.Anime.Source) {
			return invalid
		}
		details := organizer{Priority: "normal", Adaptation: "unknown"}
		if len(row.Organizer) > 0 {
			if err := json.Unmarshal(row.Organizer, &details); err != nil {
				return err
			}
		}
		if err := details.validate(); err != nil {
			return err
		}
	}
	var titles []struct {
		Title  string `json:"title"`
		Source string `json:"source_url"`
		Cover  string `json:"cover_url"`
	}
	if err := json.Unmarshal(data.Titles, &titles); err != nil {
		return err
	}
	for _, row := range titles {
		if row.Title == "" || !validMediaURL(row.Source) || !validMediaURL(row.Cover) {
			return invalid
		}
	}
	var synced []struct{ Item externalItem }
	if err := json.Unmarshal(data.Synced, &synced); err != nil {
		return err
	}
	for _, row := range synced {
		if !validMediaURL(row.Item.URL) {
			return invalid
		}
	}
	return nil
}
