// pictures.go: posters, stills and photos uploaded by staff (PICTURES_RND). The generated
// /poster and /img addresses stay the entry point and redirect to an uploaded file.
package web

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"bunshinjutsu/internal/perm"
	"bunshinjutsu/internal/pics"
	"bunshinjutsu/internal/store"
)

var picKinds = map[string]struct {
	label, mainLabel string
	box              pics.Box
	stills           bool
}{
	store.PicTitle:  {"Сеттинг", "Постер", pics.Poster, true},
	store.PicPerson: {"Личность", "Фото", pics.Photo, false},
	store.PicChar:   {"Персонаж", "Фото", pics.Photo, false},
	store.PicStudio: {"Студия", "Логотип", pics.Photo, false},
}

func (s *Server) picsDir() string { return filepath.Join(s.cfg.Root, "pics") }

func picURL(name string) string { return "/pics/" + name }

// picRedirect sends the uploaded file instead of the generated SVG; false when there is none.
// Wide (a still) cycles through the stills by frame; a plain poster falls back to the first still.
func (s *Server) picRedirect(w http.ResponseWriter, r *http.Request, kind, slug string, wide bool, frame int) bool {
	p, ok := s.st.Picture(kind, slug)
	if !ok {
		return false
	}
	name := p.Main
	switch {
	case wide && len(p.Stills) == 0:
		return false
	case wide:
		name = p.Stills[max(frame, 0)%len(p.Stills)]
	case name == "":
		name = p.Stills[0]
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.Redirect(w, r, picURL(name), http.StatusFound)
	return true
}

// picCredit is the source line shown under the pictures of a record (template func).
func (s *Server) picCredit(kind, slug string) string {
	p, _ := s.st.Picture(kind, slug)
	return p.Credit
}

// picMain is the poster or photo URL of a record, "" if none.
func (s *Server) picMain(kind, slug string) string {
	if p, ok := s.st.Picture(kind, slug); ok && p.Main != "" {
		return picURL(p.Main)
	}
	return ""
}

// servePics serves GET /pics/{file}: the name is the content hash, so it never changes.
func (s *Server) servePics(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !pics.Name.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.picsDir(), name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	var mod time.Time
	if st, err := f.Stat(); err == nil {
		mod = st.ModTime()
	}
	http.ServeContent(w, r, "", mod, f)
}

// ---------- the form ----------

type picTarget struct {
	Kind, Slug, Name, Href, Label, MainLabel string
	Stills                                   bool
}

type picForm struct {
	X      picTarget
	P      store.Picture
	Max    int
	Error  string
	Credit string
}

func (s *Server) picTargetOf(kind, slug string) (picTarget, bool) {
	k, ok := picKinds[kind]
	if !ok {
		return picTarget{}, false
	}
	x := picTarget{Kind: kind, Slug: slug, Label: k.label, MainLabel: k.mainLabel, Stills: k.stills}
	switch kind {
	case store.PicTitle:
		t, ok := s.st.TitleBySlug(slug)
		x.Name, x.Href = t.Title, titleURL(t)
		return x, ok
	case store.PicPerson:
		p, ok := s.st.Person(slug)
		x.Name, x.Href = p.Name, "/p/"+slug
		return x, ok
	case store.PicChar:
		c, ok := s.st.Character(slug)
		x.Name, x.Href = c.Name, "/c/"+slug
		return x, ok
	default:
		st, ok := s.st.Studio(slug)
		x.Name, x.Href = st.Name, "/studio/"+slug
		return x, ok
	}
}

func (s *Server) requirePictures(w http.ResponseWriter, r *http.Request) (*Viewer, picTarget, bool) {
	v := viewerOf(r)
	if v.User == nil {
		redirect(w, r, "/login?back="+r.URL.Path)
		return nil, picTarget{}, false
	}
	if !v.Can(perm.Pictures) {
		s.forbidden(w, r, "Картинки загружают сотрудники.")
		return nil, picTarget{}, false
	}
	x, ok := s.picTargetOf(r.PathValue("kind"), r.PathValue("slug"))
	if !ok {
		s.notFound(w, r)
		return nil, picTarget{}, false
	}
	return v, x, true
}

func (s *Server) picturesPage(w http.ResponseWriter, r *http.Request, f picForm, code int) {
	p, _ := s.st.Picture(f.X.Kind, f.X.Slug)
	f.P, f.Max = p, store.MaxStills
	if f.Error == "" {
		f.Credit = p.Credit
	}
	s.render(w, r, code, "pictures", Page{Title: "Картинки — " + f.X.Name, Crumbs: []Crumb{{f.X.Name, f.X.Href}, {Label: "Картинки"}}, Data: f})
}

func (s *Server) pictures(w http.ResponseWriter, r *http.Request) {
	if _, x, ok := s.requirePictures(w, r); ok {
		s.picturesPage(w, r, picForm{X: x}, http.StatusOK)
	}
}

// picturesSave handles POST /admin/pictures/{kind}/{slug} (multipart; the CSRF middleware checks the token).
func (s *Server) picturesSave(w http.ResponseWriter, r *http.Request) {
	v, x, ok := s.requirePictures(w, r)
	if !ok {
		return
	}
	cur, _ := s.st.Picture(x.Kind, x.Slug)
	nx := store.Picture{Kind: x.Kind, Slug: x.Slug, Main: cur.Main, Credit: trim(strings.TrimSpace(r.PostFormValue("credit")), 200)}
	fail := func(msg string) {
		s.picturesPage(w, r, picForm{X: x, Error: msg, Credit: nx.Credit}, http.StatusUnprocessableEntity)
	}
	box := picKinds[x.Kind].box
	if r.PostFormValue("main_del") == "1" {
		nx.Main = ""
	}
	if fh := formFiles(r, "main"); len(fh) > 0 {
		name, err := s.savePic(fh[0], box)
		if err != nil {
			fail(x.MainLabel + strings.TrimPrefix(err.Error(), pics.ErrBad.Error()) + ".")
			return
		}
		nx.Main = name
	}
	if x.Stills {
		for i, f := range cur.Stills {
			if r.PostFormValue("still_del_"+strconv.Itoa(i)) != "1" {
				nx.Stills = append(nx.Stills, f)
			}
		}
		add := formFiles(r, "stills")
		if len(nx.Stills)+len(add) > store.MaxStills {
			fail("Кадров — не больше " + strconv.Itoa(store.MaxStills) + ".")
			return
		}
		for _, fh := range add {
			name, err := s.savePic(fh, pics.Still)
			if err != nil {
				fail("Кадр «" + fh.Filename + "»" + strings.TrimPrefix(err.Error(), pics.ErrBad.Error()) + ".")
				return
			}
			nx.Stills = append(nx.Stills, name)
		}
	}
	if err := s.st.PutPicture(nx, v.ID()); err != nil {
		http.Error(w, "internal error", 500)
		return
	}
	used := s.st.PictureFiles() // a file may be shared by records with the same picture
	for _, old := range append([]string{cur.Main}, cur.Stills...) {
		if old != "" && !used[old] {
			os.Remove(filepath.Join(s.picsDir(), old))
		}
	}
	redirect(w, r, "/admin/pictures/"+x.Kind+"/"+x.Slug+"?m=saved")
}

func formFiles(r *http.Request, field string) []*multipart.FileHeader {
	if r.MultipartForm == nil {
		return nil
	}
	var out []*multipart.FileHeader
	for _, fh := range r.MultipartForm.File[field] {
		if fh.Size > 0 {
			out = append(out, fh)
		}
	}
	return out
}

func (s *Server) savePic(fh *multipart.FileHeader, box pics.Box) (string, error) {
	if fh.Size > pics.MaxBytes {
		return "", fmt.Errorf("%w: больше %d МБ", pics.ErrBad, pics.MaxBytes>>20)
	}
	f, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, pics.MaxBytes+1))
	if err != nil {
		return "", err
	}
	data, err := pics.Process(raw, box)
	if err != nil {
		return "", err
	}
	return pics.Save(s.picsDir(), data)
}
