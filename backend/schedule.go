package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type schedules struct {
	token string
	mu    sync.Mutex
	cache map[string]scheduleCache
	fetch [2]sync.Mutex
}

type scheduleCache struct {
	at    time.Time
	items []release
	err   error
}

type release struct {
	Title   string    `json:"title"`
	Route   string    `json:"route"`
	Track   string    `json:"airType"`
	Episode int       `json:"episodeNumber"`
	First   int       `json:"subtractedEpisodeNumber"`
	At      time.Time `json:"episodeDate"`
	Status  string    `json:"airingStatus"`
}

func (a *App) schedule(w http.ResponseWriter, r *http.Request) {
	track := r.URL.Query().Get("track")
	if track != "sub" && track != "dub" {
		problem(w, http.StatusBadRequest, "Choose Sub or Dub.")
		return
	}
	items, err := a.schedules.upcoming(r.Context(), track, time.Now())
	if err != nil {
		problem(w, http.StatusBadGateway, "Could not load the airing timetable. Please try again later.")
		return
	}
	source := "community"
	if a.schedules.token != "" {
		source = "animeschedule"
	}
	respond(w, http.StatusOK, struct {
		Source string    `json:"source"`
		Items  []release `json:"items"`
	}{source, items})
}

func (s *schedules) upcoming(ctx context.Context, track string, now time.Time) ([]release, error) {
	year, week := now.UTC().ISOWeek()
	key := fmt.Sprintf("%s/%d/%d", track, year, week)
	// Only callers for the same track wait for each other.
	lock := &s.fetch[0]
	if track == "dub" {
		lock = &s.fetch[1]
	}
	lock.Lock()
	defer lock.Unlock()
	s.mu.Lock()
	cached, ok := s.cache[key]
	s.mu.Unlock()
	if ok {
		ttl := 10 * time.Minute
		if cached.err != nil {
			ttl = time.Minute
		}
		if now.Sub(cached.at) < ttl {
			return futureReleases(cached.items, now), cached.err
		}
	}
	client := &http.Client{Timeout: 6 * time.Second}
	var items []release
	var err error
	if s.token == "" {
		items, err = communitySchedule(ctx, client, track, now)
	} else {
		items, err = s.officialSchedule(ctx, client, track, now)
	}
	if err != nil {
		if ctx.Err() == nil {
			s.store(key, scheduleCache{at: now, err: err})
		}
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].At.Before(items[j].At) })
	s.store(key, scheduleCache{at: now, items: items})
	return futureReleases(items, now), nil
}

func (s *schedules) store(key string, value scheduleCache) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = make(map[string]scheduleCache)
	}
	for old, cached := range s.cache {
		if value.at.Sub(cached.at) >= 10*time.Minute {
			delete(s.cache, old)
		}
	}
	s.cache[key] = value
}

func (s *schedules) officialSchedule(ctx context.Context, client *http.Client, track string, now time.Time) ([]release, error) {
	items := []release{}
	for _, date := range []time.Time{now, now.AddDate(0, 0, 7)} {
		year, week := date.UTC().ISOWeek()
		query := url.Values{"year": {strconv.Itoa(year)}, "week": {strconv.Itoa(week)}, "tz": {"Etc/UTC"}}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			"https://animeschedule.net/api/v3/timetables/"+track+"?"+query.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+s.token)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		var weekItems []release
		if resp.StatusCode == http.StatusOK {
			err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&weekItems)
		} else {
			err = fmt.Errorf("AnimeSchedule returned %d", resp.StatusCode)
		}
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		for _, item := range weekItems {
			if item.Track == track && item.Episode > 0 && item.Title != "" && !strings.EqualFold(item.Status, "delayed-air") {
				items = append(items, item)
			}
		}
	}
	return items, nil
}

func communitySchedule(ctx context.Context, client *http.Client, track string, now time.Time) ([]release, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://raw.githubusercontent.com/RockinChaos/AniSchedule/master/raw/"+track+"-schedule.json", nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("community schedule returned %d", response.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 8<<20))
	items := []release{}
	until := now.AddDate(0, 0, 14)
	if track == "dub" {
		var rows []struct {
			release
			English string `json:"english"`
			Media   struct {
				Anime struct {
					IsAdult bool `json:"isAdult"`
				} `json:"media"`
			} `json:"media"`
		}
		if err := decoder.Decode(&rows); err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.Media.Anime.IsAdult || strings.EqualFold(row.Status, "delayed-air") || row.Episode < 1 || row.At.Before(now) || row.At.After(until) {
				continue
			}
			if row.English != "" {
				row.Title = row.English
			}
			row.Track = track
			items = append(items, row.release)
		}
		return items, nil
	}
	var rows []struct {
		ID      int  `json:"id"`
		IsAdult bool `json:"isAdult"`
		Title   struct {
			English string `json:"english"`
			Romaji  string `json:"romaji"`
		} `json:"title"`
		Schedule struct {
			Nodes []struct {
				Episode int   `json:"episode"`
				Airing  int64 `json:"airingAt"`
			} `json:"nodes"`
		} `json:"airingSchedule"`
	}
	if err := decoder.Decode(&rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.IsAdult {
			continue
		}
		title := row.Title.English
		if title == "" {
			title = row.Title.Romaji
		}
		for _, node := range row.Schedule.Nodes {
			at := time.Unix(node.Airing, 0).UTC()
			if title != "" && node.Episode > 0 && at.After(now) && !at.After(until) {
				items = append(items, release{Title: title, Route: strconv.Itoa(row.ID), Track: track, Episode: node.Episode, At: at})
			}
		}
	}
	return items, nil
}

func futureReleases(items []release, now time.Time) []release {
	index := sort.Search(len(items), func(i int) bool { return items[i].At.After(now) })
	return items[index:]
}
