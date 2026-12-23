package backend

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type organizer struct {
	Priority   string   `json:"priority"`
	Pinned     bool     `json:"pinned"`
	PlanNote   string   `json:"planNote"`
	Moods      []string `json:"moods"`
	Adaptation string   `json:"adaptation"`
	Evidence   string   `json:"evidence"`
}

func (value *organizer) validate() error {
	if !slices.Contains([]string{"low", "normal", "high"}, value.Priority) ||
		!slices.Contains([]string{"unknown", "complete", "incomplete"}, value.Adaptation) {
		return errors.New("Choose a valid priority and adaptation label.")
	}
	value.PlanNote = strings.TrimSpace(value.PlanNote)
	if utf8.RuneCountInString(value.PlanNote) > 1000 || len(value.Moods) > 8 {
		return errors.New("Use up to 1,000 characters for your note and up to eight moods.")
	}
	moods := make([]string, 0, len(value.Moods))
	for _, mood := range value.Moods {
		mood = strings.ToLower(strings.TrimSpace(mood))
		if mood == "" || slices.Contains(moods, mood) {
			continue
		}
		if utf8.RuneCountInString(mood) > 40 {
			return errors.New("Each mood can have up to 40 characters.")
		}
		moods = append(moods, mood)
	}
	value.Moods = moods
	value.Evidence = strings.TrimSpace(value.Evidence)
	if value.Evidence != "" {
		link, err := url.Parse(value.Evidence)
		if err != nil || link.Hostname() == "" || link.User != nil || len(value.Evidence) > 1000 ||
			(link.Scheme != "https" && link.Scheme != "http") {
			return errors.New("Use an HTTP or HTTPS link for the adaptation reference.")
		}
	}
	return nil
}

func (a *App) animeSources(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if id >= firstCustomAnime {
		respond(w, http.StatusOK, []any{})
		return
	}
	var value struct {
		Data []struct {
			Relation string `json:"relation"`
			Entries  []struct {
				ID   int    `json:"mal_id"`
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"entry"`
		} `json:"data"`
	}
	if err := a.catalog.get(r.Context(), "/anime/"+strconv.Itoa(id)+"/relations?sfw=true", &value); err != nil {
		catalogProblem(w, err)
		return
	}
	type source struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	sources := []source{}
	for _, relation := range value.Data {
		if strings.EqualFold(relation.Relation, "adaptation") {
			for _, entry := range relation.Entries {
				if entry.Type == "manga" && entry.ID > 0 {
					sources = append(sources, source{entry.ID, entry.Name})
				}
			}
		}
	}
	respond(w, http.StatusOK, sources)
}
