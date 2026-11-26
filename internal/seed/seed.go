// Package seed loads the demo catalogue (48 fictional titles exported from the
// mockup) into an empty store.
package seed

import (
	_ "embed"
	"encoding/json"

	"bunshinjutsu/internal/store"
)

//go:embed titles.json
var titlesJSON []byte

func Titles() ([]store.Title, error) {
	var ts []store.Title
	err := json.Unmarshal(titlesJSON, &ts)
	return ts, err
}

// Load inserts the demo titles if the store has none. Returns how many were added.
func Load(s *store.Store) (int, error) {
	if s.TitleCount() > 0 {
		return 0, nil
	}
	ts, err := Titles()
	if err != nil {
		return 0, err
	}
	for _, t := range ts {
		t.ID = 0
		if _, err := s.PutTitle(t); err != nil {
			return 0, err
		}
	}
	return len(ts), nil
}
