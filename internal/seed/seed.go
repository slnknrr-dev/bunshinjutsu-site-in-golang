// Package seed loads the demo catalogue (48 fictional titles, their people,
// characters, studios and dubs, all exported from the mockup) into a store.
package seed

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"bunshinjutsu/internal/store"
)

//go:embed titles.json
var titlesJSON []byte

//go:embed people.json
var peopleJSON []byte

func Titles() ([]store.Title, error) {
	var ts []store.Title
	err := json.Unmarshal(titlesJSON, &ts)
	return ts, err
}

// Load inserts the demo titles if the store has none, then the demo people,
// studios, characters and dubs if there are no people yet (so an existing
// database gets them too). Returns how many titles were added.
func Load(s *store.Store) (int, error) {
	n := 0
	if s.TitleCount() == 0 {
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
		n = len(ts)
	}
	if s.PeopleCount() == 0 {
		if err := loadPeople(s); err != nil {
			return n, err
		}
	}
	if len(s.Sections()) == 0 {
		for _, x := range Sections {
			if _, err := s.PutSection(x); err != nil {
				return n, err
			}
		}
	}
	if len(s.TimedOf(0, 0, 0)) == 0 {
		for _, x := range Timed {
			if t, ok := s.TitleBySlug(x.Slug); ok {
				x.T.TitleID = t.ID
				if _, err := s.AddTimed(x.T); err != nil {
					return n, err
				}
			}
		}
	}
	return n, nil
}

// Timed are the timed achievements of the mockup (ACHIEVEMENTS_RND §4); titles by slug.
var Timed = []struct {
	Slug string
	T    store.TimedAch
}{
	{"1-first-frost", store.TimedAch{S: 1, E: 2, T: 1380, Icon: "🌉", Title: "Разговор на мосту", Desc: "Досмотреть сцену на мосту без перемотки"}},
	{"1-first-frost", store.TimedAch{S: 1, E: 1, T: 1900, Icon: "✉", Title: "Чужое письмо", Desc: "Увидеть, кто написал письмо"}},
	{"13-noon-sun-blade", store.TimedAch{S: 1, E: 1, T: 1150, Icon: "⚔", Title: "Полуденный удар", Desc: "Первая дуэль — от начала до конца"}},
	{"27-lighthouse-at-map-s-edge", store.TimedAch{T: 4200, Icon: "🗼", Title: "Луч маяка", Desc: "Финальный кадр фильма без перемотки"}},
}

// Sections are the forum sections of the mockup (COMMUNITY_RND §5).
var Sections = []store.ForumSection{
	{Title: "Новости и анонсы", Desc: "Официальные объявления администрации", StaffNew: true, Order: 1},
	{Title: "Обсуждение дорам", Desc: "Корея, Китай, Япония, Таиланд", Order: 2},
	{Title: "Аниме и манга", Desc: "Сезоны, экранизации, первоисточники", Order: 3},
	{Title: "Сеттинги и правки", Desc: "Обсуждение вкладов, споры о правках, заявки на ведение", MinLevel: 1, Order: 4},
	{Title: "Закрытый клуб", Desc: "Для доверенных участников", MinLevel: 2, Order: 5},
	{Title: "Техподдержка", Desc: "Проблемы с плеером, почтой, аккаунтом", Order: 6},
}

type peopleFile struct {
	Studios    []store.Studio `json:"studios"`
	People     []store.Person `json:"people"`
	Characters []struct {
		store.Character
		Title string `json:"title"`
	} `json:"characters"`
	Dubs []struct {
		Studio string           `json:"studio"`
		Title  string           `json:"title"`
		Kind   string           `json:"kind"`
		Cast   []store.DubVoice `json:"cast"`
	} `json:"dubs"`
	Credits []struct {
		store.Credits
		Title string `json:"title"`
	} `json:"credits"`
}

// loadPeople skips records of titles that are not in the store (renamed or deleted).
func loadPeople(s *store.Store) error {
	var f peopleFile
	if err := json.Unmarshal(peopleJSON, &f); err != nil {
		return err
	}
	id := func(slug string) int64 {
		t, _ := s.TitleBySlug(slug)
		return t.ID
	}
	for _, x := range f.Studios {
		if err := s.PutStudio(x); err != nil {
			return err
		}
	}
	for _, x := range f.People {
		if err := s.PutPerson(x); err != nil {
			return err
		}
	}
	for _, x := range f.Characters {
		if x.TitleID = id(x.Title); x.TitleID == 0 {
			continue
		}
		if err := s.PutCharacter(x.Character); err != nil {
			return fmt.Errorf("seed: character %s: %w", x.Slug, err)
		}
	}
	for _, x := range f.Dubs {
		d := store.Dub{TitleID: id(x.Title), Studio: x.Studio, Kind: x.Kind, Cast: x.Cast}
		if d.TitleID == 0 {
			continue
		}
		if _, err := s.PutDub(d); err != nil {
			return fmt.Errorf("seed: dub %s/%s: %w", x.Title, x.Studio, err)
		}
	}
	for _, x := range f.Credits {
		if x.TitleID = id(x.Title); x.TitleID == 0 {
			continue
		}
		if err := s.PutCredits(x.Credits); err != nil {
			return fmt.Errorf("seed: credits %s: %w", x.Title, err)
		}
	}
	return nil
}
