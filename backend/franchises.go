package backend

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type franchiseLink struct {
	Parent int `json:"parent"`
	Child  int `json:"child"`
}

type franchiseRelations struct {
	Items []anime         `json:"items"`
	Links []franchiseLink `json:"links"`
}

type fullAnime struct {
	catalogAnime
	Relations []struct {
		Kind    string `json:"relation"`
		Entries []struct {
			ID     int    `json:"mal_id"`
			Kind   string `json:"type"`
			Title  string `json:"name"`
			Type   string `json:"media_type"`
			Images struct {
				JPG struct {
					Large string `json:"large_image_url"`
					Image string `json:"image_url"`
				} `json:"jpg"`
			} `json:"images"`
		} `json:"entry"`
	} `json:"relations"`
}

func (c catalog) fullAnime(ctx context.Context, ids []int) ([]fullAnime, error) {
	query := url.Values{"sfw": {"true"}}
	for _, id := range ids[1:] {
		query.Add("ids", strconv.Itoa(id))
	}
	var data struct {
		Data     fullAnime   `json:"data"`
		Included []fullAnime `json:"included"`
	}
	err := c.get(ctx, "/anime/"+strconv.Itoa(ids[0])+"/full?"+query.Encode(), &data)
	return append([]fullAnime{data.Data}, data.Included...), err
}

func (a *App) franchises(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(parts) > 25 {
		problem(w, http.StatusBadRequest, "Request at most 25 titles at once.")
		return
	}
	seeds, requested := make([]int, 0, len(parts)), make(map[int]bool)
	for _, part := range parts {
		id, err := strconv.Atoi(part)
		if err != nil || id < 1 {
			problem(w, http.StatusBadRequest, "Invalid anime ID.")
			return
		}
		if !requested[id] {
			requested[id] = true
			seeds = append(seeds, id)
		}
	}
	ctx := r.Context()
	data, err := a.catalog.fullAnime(ctx, seeds)
	if err != nil {
		catalogProblem(w, err)
		return
	}
	items, links := make(map[int]anime), make(map[franchiseLink]bool)
	parents, related := []int{}, []int{}
	collect := func(data []fullAnime) {
		for _, item := range data {
			items[item.ID] = item.anime()
			for _, relation := range item.Relations {
				kind := strings.ToLower(relation.Kind)
				switch kind {
				case "prequel", "parent story", "sequel", "side story", "spin-off", "summary", "alternative version":
				default:
					continue
				}
				for _, target := range relation.Entries {
					if target.Kind != "anime" || target.ID <= 0 || target.ID == item.ID {
						continue
					}
					link := franchiseLink{item.ID, target.ID}
					switch kind {
					case "prequel", "parent story":
						link = franchiseLink{target.ID, item.ID}
						parents = append(parents, target.ID)
					case "alternative version":
						link = franchiseLink{min(item.ID, target.ID), max(item.ID, target.ID)}
					}
					links[link] = true
					related = append(related, target.ID)
					if _, found := items[target.ID]; !found {
						items[target.ID] = catalogAnime{ID: target.ID, Title: target.Title, Type: target.Type, Images: target.Images}.anime()
					}
				}
			}
		}
	}
	collect(data)
	// Resolve an additional batch of nearby titles, prioritizing known precursors.
	additional := make([]int, 0, 25)
	for _, id := range append(parents, related...) {
		if !requested[id] {
			requested[id] = true
			additional = append(additional, id)
			if len(additional) == cap(additional) {
				break
			}
		}
	}
	if len(additional) > 0 {
		if more, err := a.catalog.fullAnime(ctx, additional); err == nil {
			collect(more)
		}
	}
	result := franchiseRelations{Items: make([]anime, 0, len(items)), Links: make([]franchiseLink, 0, len(links))}
	for _, item := range items {
		result.Items = append(result.Items, item)
	}
	for link := range links {
		result.Links = append(result.Links, link)
	}
	respond(w, http.StatusOK, result)
}
