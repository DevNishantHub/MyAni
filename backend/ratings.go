package backend

import (
	"errors"
	"math"
	"strings"
	"unicode/utf8"
)

const rubricCategories = 5

type rubric struct {
	Name    string `json:"name"`
	Weights []int  `json:"weights"`
}

type rating struct {
	Mode   string    `json:"mode"`
	Value  *float64  `json:"value,omitempty"`
	Rubric *rubric   `json:"rubric,omitempty"`
	Scores []float64 `json:"scores,omitempty"`
}

func validScale(scale string) bool {
	return scale == "decimal" || scale == "stars" || scale == "bookmark"
}

func validateRubric(template *rubric) error {
	template.Name = strings.TrimSpace(template.Name)
	if template.Name == "" || utf8.RuneCountInString(template.Name) > 40 || len(template.Weights) != rubricCategories {
		return errors.New("Give the rubric a name and five category weights.")
	}
	total := 0
	for _, weight := range template.Weights {
		if weight < 0 || weight > 100 {
			return errors.New("Each rubric weight must be between 0 and 100.")
		}
		total += weight
	}
	if total == 0 {
		return errors.New("At least one rubric weight must be greater than zero.")
	}
	return nil
}

func validateRatingPreferences(settings preferences) error {
	if !validScale(settings.AnimeRating) || !validScale(settings.MangaRating) || !validScale(settings.NovelRating) {
		return errors.New("Choose a supported rating scale for each medium.")
	}
	if len(settings.Rubrics) > 8 {
		return errors.New("You can save up to eight custom rubrics.")
	}
	names := map[string]bool{"equal weights": true}
	for i := range settings.Rubrics {
		if err := validateRubric(&settings.Rubrics[i]); err != nil {
			return err
		}
		name := strings.ToLower(settings.Rubrics[i].Name)
		if names[name] {
			return errors.New("Use a different name for each rubric.")
		}
		names[name] = true
	}
	return nil
}

func (value rating) score(medium string) (*float64, error) {
	var score float64
	switch value.Mode {
	case "bookmark":
		if value.Value != nil || value.Rubric != nil || len(value.Scores) != 0 {
			return nil, errors.New("Bookmark entries do not take a score.")
		}
		return nil, nil
	case "decimal", "stars":
		limit, increments := 10.0, 10.0
		if value.Mode == "stars" {
			limit, increments = 5, 2
		}
		if value.Value == nil || *value.Value < 0 || *value.Value > limit || value.Rubric != nil || len(value.Scores) != 0 ||
			math.Abs(*value.Value*increments-math.Round(*value.Value*increments)) > 1e-8 {
			return nil, errors.New("Use a 0–10 decimal score or a 0–5 score in half stars.")
		}
		score = *value.Value * 10 / limit
	case "weighted":
		if medium != "anime" || value.Rubric == nil || value.Value != nil || len(value.Scores) != rubricCategories {
			return nil, errors.New("A weighted anime rating needs a rubric and five category scores.")
		}
		if err := validateRubric(value.Rubric); err != nil {
			return nil, err
		}
		weights := 0
		for i, points := range value.Scores {
			if points < 0 || points > 10 {
				return nil, errors.New("Each category score must be between 0 and 10.")
			}
			weight := value.Rubric.Weights[i]
			weights += weight
			score += points * float64(weight)
		}
		score /= float64(weights)
	default:
		return nil, errors.New("Choose a rating style.")
	}
	score = math.Round(score*100) / 100
	return &score, nil
}
