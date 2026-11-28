// Command demo builds a demo base from public domain films, serials, cartoons and anime:
// titles, people, studios, credits and their posters, stills and photos from Wikimedia
// Commons (PICTURES_RND §5). The list is demo.json; pictures are cached in -cache.
//
//	go run ./tools/demo -r ./var-demo
//	bunshinjutsu user add -r ./var-demo -login admin -email admin@example.org
//	bunshinjutsu serve -r ./var-demo
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/config"
	"bunshinjutsu/internal/pics"
	"bunshinjutsu/internal/store"
)

type list struct {
	Credit  string         `json:"credit"`
	Studios []store.Studio `json:"studios"`
	People  []struct {
		store.Person
		Photo string `json:"photo"`
	} `json:"people"`
	Titles []struct {
		store.Title
		Director   string   `json:"director"`
		Writer     string   `json:"writer"`
		Author     string   `json:"author"`
		Producer   string   `json:"producer"`
		Studio     string   `json:"studio"`
		Cast       []string `json:"cast"`
		Poster     string   `json:"poster"`
		Stills     []string `json:"stills"`
		Characters []struct {
			store.Character
			Actor string `json:"actor"`
			Photo string `json:"photo"`
		} `json:"characters"`
	} `json:"titles"`
	Members []string `json:"members"`
}

func main() {
	root := flag.String("r", "", "data root of the new base (must hold no titles)")
	cache := flag.String("cache", "demo-cache", "folder for downloaded pictures")
	file := flag.String("list", filepath.Join("tools", "demo", "demo.json"), "the demo list")
	flag.Parse()
	if *root == "" {
		log.Fatal("usage: go run ./tools/demo -r DIR [-cache DIR] [-list FILE]")
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		log.Fatal(err)
	}
	var l list
	if err := json.Unmarshal(raw, &l); err != nil {
		log.Fatal(err)
	}
	cfg := config.Default()
	cfg.Root = *root
	st, err := store.Open(cfg.DBDir(), store.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	if st.TitleCount() > 0 {
		log.Fatal("the base already has titles: the demo goes into an empty one")
	}
	c := &commons{dir: *cache, client: &http.Client{Timeout: time.Minute}}
	picsDir := filepath.Join(cfg.Root, "pics")
	put := func(kind, slug, main string, stills []string) {
		p := store.Picture{Kind: kind, Slug: slug, Credit: l.Credit}
		box := pics.Photo
		if kind == store.PicTitle {
			box = pics.Poster
		}
		if main != "" {
			p.Main = c.picture(main, box, picsDir)
		}
		for _, s := range stills {
			if name := c.picture(s, pics.Still, picsDir); name != "" {
				p.Stills = append(p.Stills, name)
			}
		}
		if !p.Empty() {
			must(st.PutPicture(p, 0))
		}
	}

	hue := func(i int) int { return (i * 47) % 360 }
	for i, x := range l.Studios {
		x.Hue = hue(i)
		must(st.PutStudio(x))
	}
	names := map[string]string{}
	for i, p := range l.People {
		p.Hue = hue(i + 7)
		must(st.PutPerson(p.Person))
		names[p.Slug] = p.Name
		put(store.PicPerson, p.Slug, p.Photo, nil)
	}
	var ids []int64
	for i, x := range l.Titles {
		t := x.Title
		t.Hue, t.EditPreset, t.Status, t.Quality = hue(i+3), "open", "finished", "HD"
		t.Added = time.Now().AddDate(0, 0, -i).Format("2006-01-02")
		t.Director = names[x.Director]
		for _, p := range x.Cast {
			t.Cast = append(t.Cast, names[p])
		}
		for j := range t.Seasons {
			t.Seasons[j].Aired = t.Seasons[j].Episodes
		}
		t, err := st.PutTitle(t)
		must(err)
		ids = append(ids, t.ID)
		must(st.PutCredits(store.Credits{TitleID: t.ID, Director: x.Director, Writer: x.Writer, Author: x.Author, Producer: x.Producer, Studio: x.Studio}))
		for j, ch := range x.Characters {
			ch.TitleID, ch.Original, ch.Hue = t.ID, ch.Actor, hue(i+j+11)
			must(st.PutCharacter(ch.Character))
			put(store.PicChar, ch.Slug, ch.Photo, nil)
		}
		put(store.PicTitle, t.Slug, x.Poster, x.Stills)
		log.Printf("%-32s %d stills", t.Slug, len(x.Stills))
	}

	// a few members with votes, so the site rating is not empty
	for i, login := range l.Members {
		u, err := st.CreateUser(store.User{Login: login, Email: login + "@example.org", Role: "verified", Verified: true})
		must(err)
		for j, id := range ids {
			if (i+j)%3 == 2 {
				continue // not everyone has seen everything
			}
			// each title has its own level (6.5…9.2), members scatter around it
			base := 6.5 + float64((j*37)%28)/10
			score := min(10, max(1, int(math.Round(base+float64((i*3+j*2)%5-2)*0.7))))
			like := 1
			if score < 7 {
				like = 0
			}
			must(st.SetVote(store.Vote{UserID: u.ID, TitleID: id, Score: score, Like: like}))
		}
	}
	log.Printf("done: %d titles, %d people, %d studios in %s", len(l.Titles), len(l.People), len(l.Studios), cfg.Root)
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// commons downloads a scaled copy of a file through the Commons API and keeps it in dir.
type commons struct {
	dir    string
	client *http.Client
	last   time.Time
}

const userAgent = "bunshinjutsu-demo/1.0 (https://github.com/slnknrr-dev/bunshinjutsu-site-in-golang)"

// picture returns the stored file name of a Commons file scaled for box ("" if it failed).
func (c *commons) picture(name string, box pics.Box, picsDir string) string {
	raw, err := c.fetch(name, box.W)
	if err == nil {
		if raw, err = pics.Process(raw, box); err == nil {
			var saved string
			if saved, err = pics.Save(picsDir, raw); err == nil {
				return saved
			}
		}
	}
	log.Printf("skip %q: %v", name, err)
	return ""
}

func (c *commons) fetch(name string, width int) ([]byte, error) {
	sum := sha256.Sum256([]byte(name + "|" + strconv.Itoa(width)))
	path := filepath.Join(c.dir, hex.EncodeToString(sum[:8]))
	if b, err := os.ReadFile(path); err == nil {
		return b, nil
	}
	q := url.Values{"action": {"query"}, "format": {"json"}, "titles": {"File:" + name}, "prop": {"imageinfo"},
		"iiprop": {"url"}, "iiurlwidth": {strconv.Itoa(width)}}
	b, err := c.get("https://commons.wikimedia.org/w/api.php?" + q.Encode())
	if err != nil {
		return nil, err
	}
	var r struct {
		Query struct {
			Pages map[string]struct {
				ImageInfo []struct{ URL, ThumbURL string } `json:"imageinfo"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var src string
	for _, p := range r.Query.Pages {
		if len(p.ImageInfo) > 0 {
			src = cmpOr(p.ImageInfo[0].ThumbURL, p.ImageInfo[0].URL)
		}
	}
	if src == "" {
		return nil, errors.New("no such file on Commons")
	}
	if b, err = c.get(src); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return nil, err
	}
	return b, os.WriteFile(path, b, 0o644)
}

// get is polite: one request at a time, a pause between them, retries on 429 and 5xx.
func (c *commons) get(u string) ([]byte, error) {
	for attempt := range 5 {
		if d := 400*time.Millisecond - time.Since(c.last); d > 0 {
			time.Sleep(d)
		}
		c.last = time.Now()
		req, _ := http.NewRequest("GET", u, nil)
		req.Header.Set("User-Agent", userAgent)
		resp, err := c.client.Do(req)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == 200 {
			return b, err
		}
		if resp.StatusCode != 429 && resp.StatusCode < 500 {
			return nil, fmt.Errorf("%s: %s", strings.SplitN(u, "?", 2)[0], resp.Status)
		}
		time.Sleep(time.Duration(attempt+1) * 3 * time.Second)
	}
	return nil, errors.New("Commons does not answer")
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
