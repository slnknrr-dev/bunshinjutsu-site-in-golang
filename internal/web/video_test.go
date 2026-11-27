package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bunshinjutsu/internal/media"
	"bunshinjutsu/internal/store"
)

// fakeTC stands in for ffmpeg: it writes a master playlist and records the calls.
type fakeTC struct {
	mu     sync.Mutex
	calls  []string
	fail   error
	defer_ []int
}

func (f *fakeTC) note(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeTC) Video(ctx context.Context, src, part string, o media.Options, progress func(float64)) (media.Plan, error) {
	f.note("video " + filepath.Base(part) + " " + filepath.Base(src))
	if f.fail != nil {
		return media.Plan{}, f.fail
	}
	os.MkdirAll(part, 0o755)
	os.WriteFile(filepath.Join(part, "master.m3u8"), []byte("#EXTM3U\n"), 0o644)
	progress(0.5)
	return media.Plan{Heights: []int{144}, Deferred: f.defer_}, nil
}

func (f *fakeTC) Fill(ctx context.Context, src, part string, heights []int, d float64, progress func(float64)) error {
	f.note("fill " + filepath.Base(part))
	return nil
}

func (f *fakeTC) Dub(ctx context.Context, src, part, id string, m media.Meta, progress func(float64)) error {
	f.note("dub " + id + " " + m.Name)
	return nil
}

func (f *fakeTC) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return ""
	}
	return f.calls[len(f.calls)-1]
}

// upload sends a multipart form; the CSRF token goes first unless csrf is "-".
func (c *client) upload(path, csrf string, fields map[string]string, name, body string) (int, string) {
	c.e.t.Helper()
	if csrf == "" {
		_, page := c.get("/")
		csrf = csrfRe.FindStringSubmatch(page)[1]
	}
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	if csrf != "-" {
		mw.WriteField("_csrf", csrf)
	}
	for _, k := range []string{"part", "kind", "dub", "lang", "label", "forced"} {
		if v, ok := fields[k]; ok {
			mw.WriteField(k, v)
		}
	}
	if name != "" {
		fw, _ := mw.CreateFormFile("file", name)
		io.WriteString(fw, body)
	}
	mw.Close()
	r, err := c.c.Post(c.e.ts.URL+path, mw.FormDataContentType(), &b)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer r.Body.Close()
	out, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(out)
}

func waitStatus(t *testing.T, st *store.Store, id int64, want string) store.Upload {
	t.Helper()
	for i := 0; i < 200; i++ {
		if u, _ := st.UploadByID(id); u.Status == want {
			return u
		}
		time.Sleep(10 * time.Millisecond)
	}
	u, _ := st.UploadByID(id)
	t.Fatalf("upload %d: %s (%s), want %s", id, u.Status, u.Error, want)
	return u
}

// TestUploadsFlow: rights, the CSRF field, premoderation, the queue, lazy qualities, a failure and
// its retry, dubs and subtitles (VIDEO_RND §2, §4).
func TestUploadsFlow(t *testing.T) {
	e := newEnv(t)
	fake := &fakeTC{}
	e.srv.tc = fake
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.srv.RunWorker(ctx)

	var ti store.Title
	for _, x := range e.st.Titles() {
		if !x.Draft && x.Access == 0 && len(x.Seasons) > 0 && len(e.st.Dubs(x.ID)) > 0 {
			ti = x
			break
		}
	}
	page := titleURL(ti) + "upload"
	if code, _ := e.client().get(page); code != 200 {
		t.Fatalf("guest: %d", code) // the login page after a redirect
	}
	plain, _ := e.register("plain", "plain-password")
	if code, _ := plain.get(page); code != 403 {
		t.Fatalf("user without upload: %d", code)
	}
	up := e.verified("uploader")
	if _, body := up.get(titleURL(ti)); !strings.Contains(body, `href="`+page+`"`) {
		t.Fatal("no upload link on the setting")
	}
	if code, body := up.get(page); code != 200 || !strings.Contains(body, `enctype="multipart/form-data"`) || !strings.Contains(body, "после проверки модератором") {
		t.Fatalf("form: %d", code)
	}

	video := map[string]string{"part": "s1e1", "kind": "video"}
	if code, _ := up.upload(page, "-", video, "ep.mp4", "data"); code != 403 {
		t.Fatalf("no csrf: %d", code)
	}
	if code, _ := up.upload(page, "forged-token-forged-token-forged-1", video, "ep.mp4", "data"); code != 403 {
		t.Fatalf("bad csrf: %d", code)
	}
	if code, body := up.upload(page, "", video, "ep.exe", "data"); code != 422 || !strings.Contains(body, "Видео — файл") {
		t.Fatalf("bad ext: %d", code)
	}
	if code, _ := up.upload(page, "", map[string]string{"part": "s99e1", "kind": "video"}, "ep.mp4", "data"); code != 422 {
		t.Fatalf("bad part: %d", code)
	}
	if n := len(e.st.Uploads("")); n != 0 {
		t.Fatalf("refused uploads stored: %d", n)
	}
	if ents, _ := os.ReadDir(e.srv.cfg.UploadDir()); len(ents) != 0 {
		t.Fatalf("refused files left: %d", len(ents))
	}
	if code, body := up.upload(page, "", video, "ep.mp4", "data"); code != 200 || !strings.Contains(body, "ждёт проверки") {
		t.Fatalf("upload: %d", code)
	}
	u := e.st.Uploads(store.UpPending)[0]
	src := filepath.Join(e.srv.cfg.UploadDir(), "1", "source.mp4")
	if b, _ := os.ReadFile(src); string(b) != "data" || u.Size != 4 || u.S != 1 || u.E != 1 {
		t.Fatalf("stored: %+v %q", u, b)
	}
	boss := e.admin("boss")
	if _, body := boss.get("/admin/moderation"); !strings.Contains(body, `action="/admin/uploads/1"`) {
		t.Fatal("not in premoderation")
	}
	if code, _ := up.post("/admin/uploads/1", url.Values{"action": {"approve"}}); code != 403 {
		t.Fatalf("member approved: %d", code)
	}
	boss.post("/admin/uploads/1", url.Values{"action": {"approve"}})
	waitStatus(t, e.st, 1, store.UpDone)
	if fake.last() != "video s1e1 source.mp4" {
		t.Fatalf("calls %v", fake.calls)
	}
	if _, err := os.Stat(filepath.Dir(src)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the source is kept after success")
	}
	var texts []string
	for _, n := range e.st.Notifications(e.user("uploader").ID) {
		texts = append(texts, n.Text)
	}
	if n := e.st.Notifications(e.user("uploader").ID); n[0].Href != titleURL(ti)+"season-1/episode-1" {
		t.Fatalf("notification link %q", n[0].Href)
	}
	if all := strings.Join(texts, " | "); !strings.Contains(all, "Загрузка «"+ti.Title+"», 1 сезон 1 серия: принято") || !strings.Contains(all, "Видео «"+ti.Title+"», 1 сезон 1 серия: готово") {
		t.Fatalf("notifications: %s", all)
	}

	// staff go straight to the queue; -lazy keeps the source until the first view
	fake.defer_ = []int{240, 360}
	if code, body := boss.upload(page, "", map[string]string{"part": "s1e2", "kind": "video"}, "ep2.mkv", "data2"); code != 200 || !strings.Contains(body, "в очередь") {
		t.Fatalf("staff upload: %d", code)
	}
	lz := waitStatus(t, e.st, 2, store.UpLazy)
	if len(lz.Pending) != 2 {
		t.Fatalf("pending %v", lz.Pending)
	}
	if _, err := os.Stat(filepath.Join(e.srv.cfg.UploadDir(), "2", "source.mkv")); err != nil {
		t.Fatal("the source of a lazy video is gone")
	}
	if code, _ := e.client().get("/media/" + ti.Slug + "/s1e2/master.m3u8"); code != 200 {
		t.Fatalf("master: %d", code)
	}
	waitStatus(t, e.st, 2, store.UpDone)
	if fake.last() != "fill s1e2" {
		t.Fatalf("calls %v", fake.calls)
	}
	fake.defer_ = nil

	// a failure is shown with its reason and can be retried
	fake.fail = errors.New("ffmpeg: broken file")
	boss.upload(page, "", map[string]string{"part": "s1e3", "kind": "video"}, "ep3.mp4", "x")
	failed := waitStatus(t, e.st, 3, store.UpFailed)
	if !strings.Contains(failed.Error, "broken file") {
		t.Fatalf("error %q", failed.Error)
	}
	if _, body := boss.get("/admin/uploads"); !strings.Contains(body, "broken file") || !strings.Contains(body, `value="retry"`) {
		t.Fatal("failure not shown")
	}
	fake.fail = nil
	boss.post("/admin/uploads/3", url.Values{"action": {"retry"}})
	waitStatus(t, e.st, 3, store.UpDone)

	// a dub track and subtitles
	dub := e.st.Dubs(ti.ID)[0]
	boss.upload(page, "", map[string]string{"part": "s1e1", "kind": "dub", "dub": itoa(dub.ID)}, "voice.m4a", "aac")
	waitStatus(t, e.st, 4, store.UpDone)
	if !strings.HasPrefix(fake.last(), "dub dub-"+itoa(dub.ID)+" ") {
		t.Fatalf("calls %v", fake.calls)
	}
	if code, _ := boss.upload(page, "", map[string]string{"part": "s1e1", "kind": "dub", "dub": "99999"}, "voice.m4a", "aac"); code != 422 {
		t.Fatalf("foreign dub: %d", code)
	}
	boss.upload(page, "", map[string]string{"part": "s1e1", "kind": "subs", "lang": "ru", "label": "Русские"}, "ru.srt", "1\n00:00:01,000 --> 00:00:02,000\nРеплика\n")
	waitStatus(t, e.st, 5, store.UpDone)
	if b, _ := os.ReadFile(filepath.Join(e.root, "media", ti.Slug, "s1e1", "subs", "ru", "subs.vtt")); !strings.Contains(string(b), "Реплика") {
		t.Fatalf("subs: %q", b)
	}
	if code, _ := boss.upload(page, "", map[string]string{"part": "s1e1", "kind": "subs", "lang": "Русский"}, "ru.srt", "x"); code != 422 {
		t.Fatalf("bad lang: %d", code)
	}

	// rejected: the source is removed
	up.upload(page, "", video, "ep.mp4", "again")
	id := e.st.Uploads(store.UpPending)[0].ID
	boss.post("/admin/uploads/"+itoa(id), url.Values{"action": {"reject"}, "note": {"плохое качество"}})
	if u, _ := e.st.UploadByID(id); u.Status != store.UpRejected {
		t.Fatalf("reject: %s", u.Status)
	}
	if _, err := os.Stat(filepath.Join(e.srv.cfg.UploadDir(), itoa(id))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a rejected source is kept")
	}
}

// TestUploadsOff: without ffmpeg the page says why and nothing is accepted.
func TestUploadsOff(t *testing.T) {
	e := newEnv(t)
	e.srv.tc = nil
	boss := e.admin("boss")
	ti := e.st.Titles()[0]
	if _, body := boss.get(titleURL(ti) + "upload"); !strings.Contains(body, "не настроена") || strings.Contains(body, `enctype=`) {
		t.Fatal("no notice")
	}
	if code, _ := boss.upload(titleURL(ti)+"upload", "", map[string]string{"part": "film", "kind": "video"}, "a.mp4", "x"); code != 503 {
		t.Fatalf("accepted: %d", code)
	}
}

// TestUploadGuards: only the upload address skips the middleware's CSRF check, and a member
// cannot upload into a title whose video is above their access level.
func TestUploadGuards(t *testing.T) {
	e := newEnv(t)
	e.srv.tc = &fakeTC{}
	up := e.verified("uploader")
	var open, locked store.Title
	for _, x := range e.st.Titles() {
		if !x.Draft && x.Access == 0 && open.ID == 0 {
			open = x
		} else if !x.Draft && x.Access == 0 && locked.ID == 0 {
			locked = x
		}
	}
	for _, p := range []string{titleURL(open) + "review", titleURL(open) + "edit", "/comment", "/follow"} {
		if code, _ := up.upload(p, "-", map[string]string{"kind": "video"}, "", ""); code != 403 {
			t.Fatalf("multipart POST %s without a token: %d", p, code)
		}
	}
	locked.Access = 2
	if _, err := e.st.PutTitle(locked); err != nil {
		t.Fatal(err)
	}
	part := "film"
	if len(locked.Seasons) > 0 {
		part = "s1e1"
	}
	if code, _ := up.upload(titleURL(locked)+"upload", "", map[string]string{"part": part, "kind": "video"}, "a.mp4", "x"); code != 403 || len(e.st.Uploads("")) != 0 {
		t.Fatalf("upload above the access level: %d", code)
	}
	if code, _ := up.get(titleURL(locked) + "upload"); code != 403 {
		t.Fatalf("form above the access level: %d", code)
	}
}
