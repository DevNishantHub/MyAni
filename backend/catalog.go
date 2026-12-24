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
	"unicode/utf8"
)

type anime struct {
	ID       int     `json:"id"`
	Title    string  `json:"title"`
	Image    string  `json:"image"`
	Type     string  `json:"type"`
	Year     int     `json:"year"`
	Episodes int     `json:"episodes"`
	Score    float64 `json:"score"`
	Custom   bool    `json:"custom,omitempty"`
	Source   string  `json:"source,omitempty"`
}

type catalogAnime struct {
	ID           int     `json:"mal_id"`
	Title        string  `json:"title"`
	EnglishTitle string  `json:"title_english"`
	Type         string  `json:"type"`
	Year         int     `json:"year"`
	Episodes     int     `json:"episodes"`
	Chapters     int     `json:"chapters"`
	Score        float64 `json:"score"`
	Aired        struct {
		From string `json:"from"`
	} `json:"aired"`
	Images struct {
		JPG struct {
			Large string `json:"large_image_url"`
			Image string `json:"image_url"`
		} `json:"jpg"`
	} `json:"images"`
}

func (item catalogAnime) anime() anime {
	title := item.EnglishTitle
	if title == "" {
		title = item.Title
	}
	image := item.Images.JPG.Large
	if image == "" {
		image = item.Images.JPG.Image
	}
	if parsed, err := url.Parse(image); err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		image = ""
	}
	year := item.Year
	if year == 0 && len(item.Aired.From) >= 4 {
		year, _ = strconv.Atoi(item.Aired.From[:4])
	}
	return anime{ID: item.ID, Title: title, Image: image, Type: item.Type,
		Year: year, Episodes: item.Episodes, Score: item.Score}
}

type catalog struct {
	base   string
	client *http.Client
}

type catalogError struct {
	status     int
	retryAfter string
}

func (e catalogError) Error() string { return fmt.Sprintf("Tenrai returned HTTP %d", e.status) }

func (c catalog) get(ctx context.Context, path string, value any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "MyAni/1.0")
	response, err := c.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return catalogError{response.StatusCode, response.Header.Get("Retry-After")}
	}
	return json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(value)
}

func (a *App) search(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	q := strings.TrimSpace(query.Get("q"))
	length := utf8.RuneCountInString(q)
	if length > 0 && length < 3 {
		problem(w, http.StatusBadRequest, "Enter at least 3 characters to search.")
		return
	}
	if length > 300 {
		problem(w, http.StatusBadRequest, "Search must be 300 characters or fewer.")
		return
	}
	page := 1
	if query.Has("page") {
		var err error
		page, err = strconv.Atoi(query.Get("page"))
		if err != nil || page < 1 || page > 20000 {
			problem(w, http.StatusBadRequest, "Invalid page number.")
			return
		}
	}
	params := url.Values{"page": {strconv.Itoa(page)}, "limit": {"18"}, "sfw": {"true"}}
	if q != "" {
		params.Set("q", q)
	}
	switch format := query.Get("type"); format {
	case "":
	case "tv", "movie", "ova", "special", "ona", "music", "cm", "pv", "tv_special":
		params.Set("type", format)
	default:
		problem(w, http.StatusBadRequest, "Unknown anime format.")
		return
	}
	if releaseYear := query.Get("year"); releaseYear != "" {
		year, err := strconv.Atoi(releaseYear)
		if err != nil || year < 1 || year > 9999 {
			problem(w, http.StatusBadRequest, "Invalid release year.")
			return
		}
		params.Set("year", strconv.Itoa(year))
	}
	switch query.Get("sort") {
	case "", "relevance":
		if q == "" {
			params.Set("order_by", "members")
			params.Set("sort", "desc")
		}
	case "popular":
		params.Set("order_by", "members")
		params.Set("sort", "desc")
	case "score":
		params.Set("order_by", "score")
		params.Set("sort", "desc")
	case "newest":
		params.Set("order_by", "start_date")
		params.Set("sort", "desc")
		params.Set("status_exclude", "upcoming")
	case "title":
		params.Set("order_by", "title")
		params.Set("sort", "asc")
	default:
		problem(w, http.StatusBadRequest, "Unknown catalog sort.")
		return
	}
	var result struct {
		Data       []catalogAnime `json:"data"`
		Pagination struct {
			HasNext bool `json:"has_next_page"`
			Items   struct {
				Total int `json:"total"`
			} `json:"items"`
		} `json:"pagination"`
	}
	if err := a.catalog.get(r.Context(), "/anime?"+params.Encode(), &result); err != nil {
		catalogProblem(w, err)
		return
	}
	items := make([]anime, 0, len(result.Data))
	for _, item := range result.Data {
		items = append(items, item.anime())
	}
	respond(w, http.StatusOK, struct {
		Items   []anime `json:"items"`
		HasNext bool    `json:"hasNext"`
		Total   int     `json:"total"`
	}{items, result.Pagination.HasNext, result.Pagination.Items.Total})
}

func catalogProblem(w http.ResponseWriter, err error) {
	var upstream catalogError
	if errors.As(err, &upstream) {
		switch upstream.status {
		case http.StatusNotFound:
			problem(w, http.StatusNotFound, "Anime not found in the catalog.")
			return
		case http.StatusTooManyRequests:
			if upstream.retryAfter != "" {
				w.Header().Set("Retry-After", upstream.retryAfter)
			}
			problem(w, http.StatusTooManyRequests, "The catalog is busy. Please wait a moment before trying again.")
			return
		}
	}
	problem(w, http.StatusBadGateway, "The anime catalog is temporarily unavailable. Please try again.")
}
