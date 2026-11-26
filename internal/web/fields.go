package web

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/store"
)

// Field registries for edits, merges and diffs (BACKLOG §5, REFEDIT_RND §1).
// One generic fieldset serves settings and every reference entity.

// field describes one editable property: how to show it in a diff (get) and
// how to carry it from one snapshot to another (copy).
type field[T any] struct {
	Key, Label string
	Staff      bool // only staff may change it
	Long       bool // rendered as a block in diffs
	get        func(*T) string
	copy       func(dst, src *T)
}

type fieldset[T any] []field[T]

func (fs fieldset[T]) byKey(k string) (field[T], bool) {
	for _, f := range fs {
		if f.Key == k {
			return f, true
		}
	}
	return field[T]{}, false
}

// changed lists the keys whose values differ between a and b.
func (fs fieldset[T]) changed(a, b *T) []string {
	var out []string
	for _, f := range fs {
		if f.get(a) != f.get(b) {
			out = append(out, f.Key)
		}
	}
	return out
}

// merge applies the change from→to of the given fields onto cur (three-way):
// a field is taken when cur still equals "from" (or already equals "to");
// if someone else changed it in the meantime it is a conflict.
func (fs fieldset[T]) merge(cur, from, to *T, keys []string) (T, []string) {
	out := *cur
	var conflicts []string
	for _, k := range keys {
		f, ok := fs.byKey(k)
		if !ok {
			continue
		}
		switch now := f.get(cur); {
		case now == f.get(to):
		case now == f.get(from):
			f.copy(&out, to)
		default:
			conflicts = append(conflicts, f.Label)
		}
	}
	return out, conflicts
}

func (fs fieldset[T]) diff(before, after *T, keys []string) []diffRow {
	var out []diffRow
	for _, k := range keys {
		if f, ok := fs.byKey(k); ok {
			out = append(out, diffRow{f.Label, f.get(before), f.get(after), f.Long})
		}
	}
	return out
}

type diffRow struct {
	Label, Before, After string
	Long                 bool
}

func seasonsText(ss []store.Season) string {
	var b strings.Builder
	for i, s := range ss {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d сезон · %d г. · вышло %d из %d", s.N, s.Year, s.Aired, s.Episodes)
	}
	return b.String()
}

var fields = fieldset[store.Title]{
	{Key: "title", Label: "Название", get: func(t *store.Title) string { return t.Title }, copy: func(d, s *store.Title) { d.Title = s.Title }},
	{Key: "orig", Label: "Оригинальное название", get: func(t *store.Title) string { return t.Orig }, copy: func(d, s *store.Title) { d.Orig = s.Orig }},
	{Key: "year", Label: "Год", get: func(t *store.Title) string { return strconv.Itoa(t.Year) }, copy: func(d, s *store.Title) { d.Year = s.Year }},
	{Key: "year_end", Label: "Год окончания", get: func(t *store.Title) string { return yearText(t.YearEnd) }, copy: func(d, s *store.Title) { d.YearEnd = s.YearEnd }},
	{Key: "countries", Label: "Страны", get: func(t *store.Title) string { return strings.Join(t.Countries, ", ") }, copy: func(d, s *store.Title) { d.Countries = slices.Clone(s.Countries) }},
	{Key: "genres", Label: "Жанры", get: func(t *store.Title) string { return strings.Join(t.Genres, ", ") }, copy: func(d, s *store.Title) { d.Genres = slices.Clone(s.Genres) }},
	{Key: "source", Label: "Первоисточник", get: func(t *store.Title) string { return t.Source }, copy: func(d, s *store.Title) { d.Source = s.Source }},
	{Key: "status", Label: "Статус", get: func(t *store.Title) string { return statusLabel[t.Status] }, copy: func(d, s *store.Title) { d.Status = s.Status }},
	{Key: "age", Label: "Возраст", get: func(t *store.Title) string { return t.Age }, copy: func(d, s *store.Title) { d.Age = s.Age }},
	{Key: "duration", Label: "Длительность, мин", get: func(t *store.Title) string { return strconv.Itoa(t.Duration) }, copy: func(d, s *store.Title) { d.Duration = s.Duration }},
	{Key: "quality", Label: "Качество", get: func(t *store.Title) string { return t.Quality }, copy: func(d, s *store.Title) { d.Quality = s.Quality }},
	{Key: "director", Label: "Режиссёр", get: func(t *store.Title) string { return t.Director }, copy: func(d, s *store.Title) { d.Director = s.Director }},
	{Key: "cast", Label: "В ролях", get: func(t *store.Title) string { return strings.Join(t.Cast, ", ") }, copy: func(d, s *store.Title) { d.Cast = slices.Clone(s.Cast) }},
	{Key: "description", Label: "Описание", Long: true, get: func(t *store.Title) string { return t.Description }, copy: func(d, s *store.Title) { d.Description = s.Description }},
	{Key: "seasons", Label: "Сезоны", Long: true, get: func(t *store.Title) string { return seasonsText(t.Seasons) }, copy: func(d, s *store.Title) { d.Seasons = slices.Clone(s.Seasons) }},
	{Key: "access", Label: "Уровень допуска", Staff: true, get: func(t *store.Title) string { return strconv.Itoa(t.Access) }, copy: func(d, s *store.Title) { d.Access = s.Access }},
	{Key: "edit_preset", Label: "Пресет правки", Staff: true, get: func(t *store.Title) string { return perm.PresetByID(t.EditPreset).Label }, copy: func(d, s *store.Title) { d.EditPreset = s.EditPreset }},
}

func yearText(y int) string {
	if y == 0 {
		return "—"
	}
	return strconv.Itoa(y)
}

// Setting wrappers, kept for edit.go.
func changed(a, b *store.Title) []string { return fields.changed(a, b) }
func merge(cur, from, to *store.Title, keys []string) (store.Title, []string) {
	return fields.merge(cur, from, to, keys)
}
func diffRows(before, after *store.Title, keys []string) []diffRow {
	return fields.diff(before, after, keys)
}
