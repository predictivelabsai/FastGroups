package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type env_ struct {
	srv      *httptest.Server
	client   *http.Client
	st       *Store
	dataDir  string
	mediaDir string
}

func newEnv(t *testing.T, dataDir string) *env_ {
	t.Helper()
	st, err := OpenStore(filepath.Join(dataDir, "fg.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	media := filepath.Join(dataDir, "media")
	if st.Empty() {
		if err := Seed(st, media); err != nil {
			t.Fatal(err)
		}
	}
	app, err := NewApp(st, media, []byte("test-secret-test-secret-123456"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app.Routes())
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	t.Cleanup(func() { srv.Close(); app.broker.Close(); st.Close() })
	return &env_{srv: srv, client: c, st: st, dataDir: dataDir, mediaDir: media}
}

func (e *env_) loginAs(t *testing.T, name string) User {
	t.Helper()
	users, _ := e.st.DemoUsers()
	for _, u := range users {
		if u.Name == name {
			r, err := e.client.PostForm(e.srv.URL+"/login", url.Values{"user_id": {idStr(u.ID)}})
			if err != nil || r.StatusCode != 200 {
				t.Fatalf("login: %v %v", err, r.StatusCode)
			}
			return u
		}
	}
	t.Fatalf("no persona %s", name)
	return User{}
}

func (e *env_) groupID(t *testing.T, name string) int64 {
	var id int64
	if err := e.st.db.QueryRow(`SELECT id FROM groups WHERE name=?`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func get(t *testing.T, c *http.Client, u string) (int, string) {
	t.Helper()
	r, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func postMultipart(t *testing.T, c *http.Client, u string, fields map[string]string, fileName string, file []byte) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if fileName != "" {
		fw, _ := mw.CreateFormFile("file", fileName)
		_, _ = fw.Write(file)
	}
	_ = mw.Close()
	req, _ := http.NewRequest("POST", u, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(r.Body).Decode(&out)
	return r.StatusCode, out
}

func TestSeedIsSynthetic(t *testing.T) {
	e := newEnv(t, t.TempDir())
	users, _ := e.st.DemoUsers()
	if len(users) != len(seedUsers) {
		t.Fatalf("want %d personas, got %d", len(seedUsers), len(users))
	}
	gs, _ := e.st.Groups(0, "", true)
	if len(gs) != len(seedGroups()) {
		t.Fatalf("groups: %d", len(gs))
	}
	for _, f := range []string{"seed-jooksurada.jpg", "seed-lainetus.mp4", "seed-lainetus.poster.jpg"} {
		if _, err := os.Stat(filepath.Join(e.mediaDir, f)); err != nil {
			t.Errorf("seed media missing: %s", f)
		}
	}
}

func TestLoginRequiredAndVersionChip(t *testing.T) {
	e := newEnv(t, t.TempDir())
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, _ := noRedirect.Get(e.srv.URL + "/")
	if r.StatusCode != http.StatusSeeOther || !strings.HasPrefix(r.Header.Get("Location"), "/login") {
		t.Fatalf("want redirect to login, got %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	code, body := get(t, e.client, e.srv.URL+"/login")
	if code != 200 || !strings.Contains(body, `data-testid="app-version"`) || !strings.Contains(body, VersionLabel()) {
		t.Fatalf("login page missing version chip")
	}
	e.loginAs(t, "Mari Tamm")
	code, body = get(t, e.client, e.srv.URL+"/")
	if code != 200 || !strings.Contains(body, "Tartu jooksuklubi") || !strings.Contains(body, "Avasta gruppe") {
		t.Fatalf("home: %d", code)
	}
}

func TestOpenGroupPostTextImageVideo(t *testing.T) {
	e := newEnv(t, t.TempDir())
	e.loginAs(t, "Mari Tamm")
	gid := e.groupID(t, "Tartu jooksuklubi")
	code, body := get(t, e.client, fmt.Sprintf("%s/g/%d", e.srv.URL, gid))
	if code != 200 || !strings.Contains(body, `id="composer"`) || !strings.Contains(body, "<video") {
		t.Fatalf("group page: %d", code)
	}
	base := fmt.Sprintf("%s/g/%d/messages", e.srv.URL, gid)
	code, out := postMultipart(t, e.client, base, map[string]string{"body": "Tere <b>kõigile</b>"}, "", nil)
	if code != 200 || !strings.Contains(out["html"].(string), "Tere &lt;b&gt;kõigile&lt;/b&gt;") {
		t.Fatalf("text post: %d %v", code, out)
	}
	img, _ := seedMedia.ReadFile("seed/media/saaremaa-rand.jpg")
	code, out = postMultipart(t, e.client, base, map[string]string{"body": "pilt"}, "rand.jpg", img)
	if code != 200 || !strings.Contains(out["html"].(string), `data-testid="msg-image"`) {
		t.Fatalf("image post: %d %v", code, out)
	}
	vid, _ := seedMedia.ReadFile("seed/media/lainetus.mp4")
	code, out = postMultipart(t, e.client, base, nil, "clip.mp4", vid)
	if code != 200 || !strings.Contains(out["html"].(string), `data-testid="msg-video"`) {
		t.Fatalf("video post: %d %v", code, out)
	}
	code, out = postMultipart(t, e.client, base, nil, "evil.html", []byte("<html><script>alert(1)</script></html>"))
	if code != 400 {
		t.Fatalf("html upload should be rejected, got %d %v", code, out)
	}
	code, _ = postMultipart(t, e.client, base, map[string]string{"body": "   "}, "", nil)
	if code != 400 {
		t.Fatalf("empty message should be rejected, got %d", code)
	}
	msgs, _ := e.st.Media(gid)
	var video Message
	for _, m := range msgs {
		if m.Kind == "video" && m.UserID != 0 && !strings.HasPrefix(m.Media, "seed-") {
			video = m
		}
	}
	if video.Media == "" {
		t.Fatal("uploaded video not stored")
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/media/"+video.Media, nil)
	req.Header.Set("Range", "bytes=0-99")
	r, err := e.client.Do(req)
	if err != nil || r.StatusCode != http.StatusPartialContent {
		t.Fatalf("range request: %v %d", err, r.StatusCode)
	}
	if code, _ := get(t, e.client, e.srv.URL+"/media/..%2Ffg.sqlite"); code == 200 {
		t.Fatal("path traversal served a file")
	}
}

func TestMediaPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	e := newEnv(t, dir)
	e.loginAs(t, "Jaan Kask")
	gid := e.groupID(t, "Tartu jooksuklubi")
	img, _ := seedMedia.ReadFile("seed/media/jooksurada.jpg")
	code, _ := postMultipart(t, e.client, fmt.Sprintf("%s/g/%d/messages", e.srv.URL, gid), map[string]string{"body": "enne restarti"}, "a.jpg", img)
	if code != 200 {
		t.Fatalf("post: %d", code)
	}
	e.srv.Close()
	e.st.Close()
	e2 := newEnv(t, dir) // same /data: no reseed, the upload is still there
	var n int
	_ = e2.st.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	if n != len(seedUsers) {
		t.Fatalf("reseeded or lost users: %d", n)
	}
	var media string
	if err := e2.st.db.QueryRow(`SELECT media FROM messages WHERE body='enne restarti'`).Scan(&media); err != nil {
		t.Fatal(err)
	}
	e2.loginAs(t, "Jaan Kask")
	if code, _ := get(t, e2.client, e2.srv.URL+"/media/"+media); code != 200 {
		t.Fatalf("media gone after restart: %d", code)
	}
}

func TestNonMemberCannotPostAndCanJoin(t *testing.T) {
	e := newEnv(t, t.TempDir())
	e.loginAs(t, "Mari Tamm")
	gid := e.groupID(t, "Disc golf Pirita") // Mari is not a member
	code, _ := postMultipart(t, e.client, fmt.Sprintf("%s/g/%d/messages", e.srv.URL, gid), map[string]string{"body": "hei"}, "", nil)
	if code != http.StatusForbidden {
		t.Fatalf("want 403, got %d", code)
	}
	r, err := e.client.PostForm(fmt.Sprintf("%s/g/%d/join", e.srv.URL, gid), nil)
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("join: %v", err)
	}
	code, _ = postMultipart(t, e.client, fmt.Sprintf("%s/g/%d/messages", e.srv.URL, gid), map[string]string{"body": "hei"}, "", nil)
	if code != 200 {
		t.Fatalf("post after join: %d", code)
	}
}

func TestCrossSitePostBlocked(t *testing.T) {
	e := newEnv(t, t.TempDir())
	e.loginAs(t, "Mari Tamm")
	gid := e.groupID(t, "Tartu jooksuklubi")
	req, _ := http.NewRequest("POST", fmt.Sprintf("%s/g/%d/leave", e.srv.URL, gid), nil)
	req.Header.Set("Origin", "https://evil.example")
	r, err := e.client.Do(req)
	if err != nil || r.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got %v %d", err, r.StatusCode)
	}
}

func TestGuestSignupAndCreateGroup(t *testing.T) {
	e := newEnv(t, t.TempDir())
	r, err := e.client.PostForm(e.srv.URL+"/login", url.Values{"name": {"Test Külaline"}})
	if err != nil || r.StatusCode != 200 {
		t.Fatalf("guest login: %v", err)
	}
	r, err = e.client.PostForm(e.srv.URL+"/groups", url.Values{"name": {"Uus grupp"}, "emoji": {"🎉"}, "members": {"1", "2"}})
	if err != nil || r.StatusCode != 200 || !strings.Contains(r.Request.URL.Path, "/g/") {
		t.Fatalf("create group: %v %v", err, r.Request.URL)
	}
	body, _ := io.ReadAll(r.Body)
	if !strings.Contains(string(body), "Uus grupp") || !strings.Contains(string(body), "lõi grupi") {
		t.Fatal("new group page missing content")
	}
}
