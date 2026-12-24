package backend

import "testing"

func TestPreferencesAcceptHomePalettes(t *testing.T) {
	for _, theme := range []string{"kanagawa", "tokyo-night", "rose-pine"} {
		t.Run(theme, func(t *testing.T) {
			settings := defaultPreferences()
			settings.Theme = theme
			for _, startPage := range []string{"home", "discover"} {
				settings.StartPage = startPage
				if err := settings.validate(); err != nil {
					t.Errorf("theme %q with start page %q: %v", theme, startPage, err)
				}
			}
		})
	}
}
