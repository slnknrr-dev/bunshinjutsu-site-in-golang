package web

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/url"
	"strings"
	"testing"

	"bunshinjutsu/internal/store"
)

// sendFrame posts a frame as the player does: fields, then a picture.
func (c *client) sendFrame(fields map[string]string, pic []byte) (int, string) {
	c.e.t.Helper()
	_, page := c.get("/")
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	mw.WriteField("_csrf", csrfRe.FindStringSubmatch(page)[1])
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", "frame.jpg")
	fw.Write(pic)
	mw.Close()
	r, err := c.c.Post(c.e.ts.URL+"/frames", mw.FormDataContentType(), &b)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer r.Body.Close()
	out, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(out)
}

func testJPEG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, h/2, color.RGBA{200, 40, 40, 255})
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

// TestFrames: a captured frame is checked and re-encoded, private until a published post shows it,
// and gives the post its moment and picture (PERSONA_RND §9).
func TestFrames(t *testing.T) {
	e := newEnv(t)
	boss := e.admin("boss")
	a := e.verified("alice") // contribute = 1: posts go to premoderation
	var ti store.Title
	for _, x := range e.st.Titles() {
		if !x.Draft && x.Access == 0 && len(x.Seasons) > 0 && x.Seasons[0].Aired >= 2 {
			ti = x
			break
		}
	}
	part := map[string]string{"title": itoa(ti.ID), "s": "1", "e": "2", "t": "83"}
	plain, _ := e.register("plain", "plain-password")
	if code, _ := plain.sendFrame(part, testJPEG(64, 36)); code != 403 {
		t.Fatalf("without contribute: %d", code)
	}
	if code, _ := a.sendFrame(part, []byte("<svg onload=alert(1)>")); code != 400 {
		t.Fatalf("not a picture: %d", code)
	}
	if code, _ := a.sendFrame(map[string]string{"title": itoa(ti.ID), "s": "1", "e": "99", "t": "1"}, testJPEG(64, 36)); code != 400 {
		t.Fatalf("no such episode: %d", code)
	}
	code, body := a.sendFrame(part, testJPEG(64, 36))
	if code != 200 || !strings.Contains(body, `"src":"/frames/1.jpg"`) || !strings.Contains(body, "1 сезон 2 серия · 1:23") {
		t.Fatalf("capture: %d %s", code, body)
	}
	if code, body := a.get("/frames/1.jpg"); code != 200 || !strings.HasPrefix(body, "\xff\xd8") {
		t.Fatalf("author: %d", code)
	}
	if code, _ := e.client().get("/frames/1.jpg"); code != 404 {
		t.Fatalf("guest before a post: %d", code)
	}

	p := e.st.People()[0]
	page := "/p/" + p.Slug
	if _, body := a.get(page); !strings.Contains(body, `name="il_frame" value="1"`) || !strings.Contains(body, `name="q_frame" value="1"`) {
		t.Fatal("no frame to pick in the forms")
	}
	if code, _ := a.post("/pposts", url.Values{"owner": {"p:" + p.Slug}, "kind": {"thought"}, "text": {"Свет в кадре"}, "il_frame": {"1"}}); code != 200 {
		t.Fatalf("post: %d", code)
	}
	pending := e.st.PendingPagePosts()[0]
	if pending.Illus == nil || pending.Illus.Frame != 1 || pending.Illus.T != 83 || pending.Illus.E != 2 {
		t.Fatalf("moment %+v", pending.Illus)
	}
	if code, _ := e.client().get("/frames/1.jpg"); code != 404 {
		t.Fatal("public while the post waits for moderation")
	}
	boss.post("/admin/pposts/"+itoa(pending.ID), url.Values{"action": {"approve"}})
	if code, _ := e.client().get("/frames/1.jpg"); code != 200 {
		t.Fatalf("guest after publishing: %d", code)
	}
	if _, body := e.client().get(page); !strings.Contains(body, `src="/frames/1.jpg"`) {
		t.Fatal("the post does not show the frame")
	}
	// someone else's frame cannot be used
	b := e.verified("bob")
	if code, body := b.post("/pposts", url.Values{"owner": {"p:" + p.Slug}, "kind": {"thought"}, "text": {"x"}, "il_frame": {"1"}}); code != 422 || !strings.Contains(body, "захваченного момента нет") {
		t.Fatalf("foreign frame: %d", code)
	}
	// a quote from a frame needs no title fields
	if code, _ := a.post("/quotes", url.Values{"person": {p.Slug}, "text": {"Тишина тоже реплика"}, "q_frame": {"1"}}); code != 200 {
		t.Fatalf("quote: %d", code)
	}
	if q := e.st.PendingQuotes(); len(q) != 1 || q[0].At.Frame != 1 || q[0].At.TitleID != ti.ID {
		t.Fatalf("quote moment %+v", q)
	}
}
