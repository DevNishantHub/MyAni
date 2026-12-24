package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxSyncedItems = 20000

var syncClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func remoteJSON(ctx context.Context, origin, path, token, accept string, result any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
	if err != nil {
		return errors.New("Could not build the provider request.")
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", "MyAni/1.0 (personal library sync)")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := syncClient.Do(request)
	if err != nil {
		return errors.New("The provider did not respond in time.")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Provider returned HTTP %d. Check the account and its visibility or token.", response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 32<<20)).Decode(result); err != nil {
		return errors.New("The provider returned an unreadable collection.")
	}
	return nil
}

func (a *App) fetchExternal(ctx context.Context, provider, account string) ([]externalItem, error) {
	var items []externalItem
	var err error
	switch provider {
	case "mal":
		items, err = fetchMAL(ctx, account, a.malToken)
	case "kitsu":
		items, err = fetchKitsu(ctx, account, a.kitsuToken)
	case "bangumi":
		items, err = fetchBangumi(ctx, account, a.bangumiToken)
	default:
		return nil, errors.New("Unknown collection provider.")
	}
	if err != nil {
		return nil, err
	}
	unique := make([]externalItem, 0, len(items))
	seen := make(map[string]bool)
	for _, item := range items {
		if !seen[item.ID] && item.ID != "" && item.Title != "" {
			seen[item.ID] = true
			unique = append(unique, item)
		}
	}
	return unique, nil
}

func fetchMAL(ctx context.Context, account, token string) ([]externalItem, error) {
	if token == "" {
		return nil, errors.New("Set MYANI_MAL_TOKEN on the server before enabling this connection.")
	}
	const origin = "https://api.myanimelist.net/v2"
	var user struct{ Name string }
	if err := remoteJSON(ctx, origin, "/users/@me", token, "application/json", &user); err != nil {
		return nil, err
	}
	if !strings.EqualFold(account, user.Name) {
		return nil, errors.New("The MyAnimeList token belongs to a different account.")
	}
	items := []externalItem{}
	for _, medium := range []string{"anime", "manga"} {
		const size = 100
		for offset := 0; offset < maxSyncedItems; offset += size {
			var result struct {
				Data []struct {
					Node struct {
						ID       int    `json:"id"`
						Title    string `json:"title"`
						Episodes int    `json:"num_episodes"`
						Chapters int    `json:"num_chapters"`
						Type     string `json:"media_type"`
					} `json:"node"`
					Status struct {
						Name     string `json:"status"`
						Score    int    `json:"score"`
						Episodes int    `json:"num_episodes_watched"`
						Chapters int    `json:"num_chapters_read"`
						Notes    string `json:"comments"`
					} `json:"list_status"`
				} `json:"data"`
				Paging struct{ Next string } `json:"paging"`
			}
			fields := "list_status,num_episodes,media_type"
			if medium == "manga" {
				fields = "list_status,num_chapters,media_type"
			}
			params := url.Values{"fields": {fields}, "limit": {strconv.Itoa(size)}, "offset": {strconv.Itoa(offset)}, "nsfw": {"true"}}
			if err := remoteJSON(ctx, origin, "/users/@me/"+medium+"list?"+params.Encode(), token, "application/json", &result); err != nil {
				return nil, err
			}
			for _, row := range result.Data {
				if row.Node.ID < 1 {
					continue
				}
				id := strconv.Itoa(row.Node.ID)
				item := externalItem{ID: medium + ":" + id, Title: row.Node.Title, Medium: medium, Status: row.Status.Name,
					Progress: row.Status.Episodes, Total: row.Node.Episodes, Notes: row.Status.Notes, MALID: row.Node.ID,
					URL: "https://myanimelist.net/" + medium + "/" + id}
				if medium == "manga" {
					item.Progress, item.Total = row.Status.Chapters, row.Node.Chapters
					switch row.Node.Type {
					case "manhwa", "manhua":
						item.Medium = row.Node.Type
					case "novel", "light_novel":
						item.Medium = "novel"
					}
				}
				if row.Status.Score > 0 {
					score := float64(row.Status.Score)
					item.Score = &score
				}
				items = append(items, item)
			}
			if result.Paging.Next == "" {
				break
			}
			if offset+size >= maxSyncedItems {
				return nil, errors.New("The provider collection exceeds the supported snapshot size.")
			}
		}
	}
	return items, nil
}

type kitsuResource struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

func fetchKitsu(ctx context.Context, account, token string) ([]externalItem, error) {
	const size = 500
	items := []externalItem{}
	for offset := 0; offset < maxSyncedItems; {
		var result struct {
			Data []struct {
				Attributes struct {
					Status   string   `json:"status"`
					Progress int      `json:"progress"`
					Rating   *float64 `json:"ratingTwenty"`
					Notes    string   `json:"notes"`
				} `json:"attributes"`
				Relationships map[string]struct{ Data kitsuResource } `json:"relationships"`
			} `json:"data"`
			Included []struct {
				kitsuResource
				Attributes struct {
					Title    string `json:"canonicalTitle"`
					Episodes int    `json:"episodeCount"`
					Chapters int    `json:"chapterCount"`
					Subtype  string `json:"subtype"`
				} `json:"attributes"`
			} `json:"included"`
			Links struct{ Next string } `json:"links"`
		}
		params := url.Values{"include": {"media"}, "page[limit]": {strconv.Itoa(size)}, "page[offset]": {strconv.Itoa(offset)}}
		if err := remoteJSON(ctx, "https://kitsu.app/api/edge", "/users/"+account+"/library-entries?"+params.Encode(), token, "application/vnd.api+json", &result); err != nil {
			return nil, err
		}
		metadata := make(map[kitsuResource]externalItem)
		for _, row := range result.Included {
			if row.Type != "anime" && row.Type != "manga" {
				continue
			}
			item := externalItem{ID: row.Type + ":" + row.ID, Title: row.Attributes.Title, Medium: row.Type,
				Total: row.Attributes.Episodes, URL: "https://kitsu.app/" + row.Type + "/" + url.PathEscape(row.ID)}
			if row.Type == "manga" {
				item.Total = row.Attributes.Chapters
				if readingMedium(row.Attributes.Subtype) {
					item.Medium = row.Attributes.Subtype
				}
			}
			metadata[row.kitsuResource] = item
		}
		for _, row := range result.Data {
			for _, relation := range []string{"media", "anime", "manga"} {
				item, ok := metadata[row.Relationships[relation].Data]
				if !ok {
					continue
				}
				item.Progress, item.Status, item.Notes = row.Attributes.Progress, row.Attributes.Status, row.Attributes.Notes
				if row.Attributes.Rating != nil {
					score := *row.Attributes.Rating / 2
					item.Score = &score
				}
				items = append(items, item)
				break
			}
		}
		if len(result.Data) > 0 && len(metadata) == 0 {
			return nil, errors.New("Kitsu did not send titles for this library.")
		}
		if result.Links.Next == "" {
			return items, nil
		}
		// Follow the server's offset because it may return smaller pages than requested.
		next, err := url.Parse(result.Links.Next)
		if err != nil {
			return nil, err
		}
		following, err := strconv.Atoi(next.Query().Get("page[offset]"))
		if err != nil || following <= offset {
			return nil, errors.New("Kitsu sent an invalid next page.")
		}
		offset = following
	}
	return nil, errors.New("The provider collection exceeds the supported snapshot size.")
}

func fetchBangumi(ctx context.Context, account, token string) ([]externalItem, error) {
	const size = 50
	items := []externalItem{}
	statuses := map[int]string{1: "planned", 2: "completed", 3: "current", 4: "on_hold", 5: "dropped"}
	for _, subjectType := range []string{"1", "2"} {
		for offset := 0; offset < maxSyncedItems; offset += size {
			var result struct {
				Total int
				Data  []struct {
					ID       int    `json:"subject_id"`
					Status   int    `json:"type"`
					Rating   int    `json:"rate"`
					Progress int    `json:"ep_status"`
					Notes    string `json:"comment"`
					Subject  struct {
						Name     string `json:"name"`
						Chinese  string `json:"name_cn"`
						Eps      int    `json:"eps"`
						Platform string `json:"platform"`
					} `json:"subject"`
				}
			}
			params := url.Values{"subject_type": {subjectType}, "limit": {strconv.Itoa(size)}, "offset": {strconv.Itoa(offset)}}
			if err := remoteJSON(ctx, "https://api.bgm.tv/v0", "/users/"+url.PathEscape(account)+"/collections?"+params.Encode(), token, "application/json", &result); err != nil {
				return nil, err
			}
			for _, row := range result.Data {
				if row.ID < 1 {
					continue
				}
				id := strconv.Itoa(row.ID)
				item := externalItem{ID: id, Title: row.Subject.Name, Medium: "anime", Progress: row.Progress,
					Total: row.Subject.Eps, Status: statuses[row.Status], Notes: row.Notes, URL: "https://bgm.tv/subject/" + id}
				if item.Title == "" {
					item.Title = row.Subject.Chinese
				}
				if subjectType == "1" {
					item.Medium = "manga"
					if strings.Contains(row.Subject.Platform, "小说") {
						item.Medium = "novel"
					}
				}
				if row.Rating > 0 {
					score := float64(row.Rating)
					item.Score = &score
				}
				items = append(items, item)
			}
			if offset+len(result.Data) >= result.Total || len(result.Data) == 0 {
				break
			}
			if offset+size >= maxSyncedItems {
				return nil, errors.New("The provider collection exceeds the supported snapshot size.")
			}
		}
	}
	return items, nil
}
