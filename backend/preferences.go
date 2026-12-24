package backend

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type preferences struct {
	DisplayName     string   `json:"displayName"`
	Theme           string   `json:"theme"`
	StartPage       string   `json:"startPage"`
	DiscoverView    string   `json:"discoverView"`
	DiscoverSort    string   `json:"discoverSort"`
	DiscoverFormat  string   `json:"discoverFormat"`
	DiscoverYear    string   `json:"discoverYear"`
	WatchlistView   string   `json:"watchlistView"`
	WatchlistSort   string   `json:"watchlistSort"`
	WatchlistFilter string   `json:"watchlistFilter"`
	Audio           string   `json:"audio"`
	FillerOnly      bool     `json:"fillerOnly"`
	ScheduleTrack   string   `json:"scheduleTrack"`
	Timezone        string   `json:"timezone"`
	AnimeRating     string   `json:"animeRating"`
	MangaRating     string   `json:"mangaRating"`
	NovelRating     string   `json:"novelRating"`
	Rubrics         []rubric `json:"rubrics"`
}

func defaultPreferences() preferences {
	return preferences{
		Theme: "light", StartPage: "home", DiscoverView: "split", DiscoverSort: "relevance",
		WatchlistView: "split", WatchlistSort: "updated", WatchlistFilter: "all", Audio: "sub", ScheduleTrack: "dub",
		AnimeRating: "decimal", MangaRating: "stars", NovelRating: "bookmark", Rubrics: []rubric{},
	}
}

func (a *App) getPreferences(w http.ResponseWriter, r *http.Request) {
	settings := defaultPreferences()
	var data []byte
	err := a.db.QueryRowContext(r.Context(), `SELECT preferences FROM owner_preferences WHERE owner_id = 1`).Scan(&data)
	if err == nil {
		err = json.Unmarshal(data, &settings)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, settings)
}

func (a *App) savePreferences(w http.ResponseWriter, r *http.Request) {
	settings := defaultPreferences()
	if !decode(w, r, &settings) {
		return
	}
	settings.DisplayName = strings.TrimSpace(settings.DisplayName)
	if settings.Rubrics == nil {
		settings.Rubrics = []rubric{}
	}
	if err := settings.validate(); err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := json.Marshal(settings)
	if err == nil {
		_, err = a.db.ExecContext(r.Context(), `INSERT INTO owner_preferences (owner_id, preferences) VALUES (1, $1)
			ON CONFLICT (owner_id) DO UPDATE SET preferences = excluded.preferences`, data)
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, settings)
}

func (settings preferences) validate() error {
	if utf8.RuneCountInString(settings.DisplayName) > 60 || strings.ContainsAny(settings.DisplayName, "\r\n") {
		return errors.New("Use a display name of up to 60 characters on one line.")
	}
	for _, option := range []struct {
		value   string
		choices []string
	}{
		{settings.Theme, []string{"light", "dark", "system", "kanagawa", "tokyo-night", "rose-pine"}},
		{settings.StartPage, []string{"home", "discover", "watchlist", "schedule", "diary", "reading"}},
		{settings.DiscoverView, []string{"split", "grouped"}},
		{settings.DiscoverSort, []string{"relevance", "popular", "score", "newest", "title"}},
		{settings.DiscoverFormat, []string{"", "tv", "movie", "ova", "special", "ona", "music", "cm", "pv", "tv_special"}},
		{settings.WatchlistView, []string{"split", "grouped"}},
		{settings.WatchlistSort, []string{"updated", "title", "score", "priority"}},
		{settings.WatchlistFilter, []string{"all", "planned", "watching", "completed", "on_hold", "dropped"}},
		{settings.Audio, []string{"sub", "dub"}},
		{settings.ScheduleTrack, []string{"sub", "dub"}},
	} {
		if !slices.Contains(option.choices, option.value) {
			return errors.New("One or more selected defaults are invalid.")
		}
	}
	if settings.DiscoverYear != "" {
		year, err := strconv.Atoi(settings.DiscoverYear)
		if err != nil || year < 1917 || year > time.Now().Year()+1 || strconv.Itoa(year) != settings.DiscoverYear {
			return errors.New("Choose a valid release year.")
		}
	}
	if settings.Timezone != "" {
		if _, err := time.LoadLocation(settings.Timezone); err != nil || len(settings.Timezone) > 100 || settings.Timezone == "Local" {
			return errors.New("Choose a valid timezone.")
		}
	}
	return validateRatingPreferences(settings)
}
