package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed static
var staticFS embed.FS

const (
	cookieName     = "fg_session"
	maxUploadBytes = 50 << 20 // 50 MB per image/video
	maxBodyRunes   = 4000
	pageSize       = 60
)

type App struct {
	st       *Store
	mediaDir string
	secret   []byte
	broker   *Broker
	loc      *time.Location
}

func NewApp(st *Store, mediaDir string, secret []byte) (*App, error) {
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(env("TZ_DISPLAY", "Europe/Tallinn"))
	if err != nil {
		loc = time.UTC
	}
	return &App{st: st, mediaDir: mediaDir, secret: secret, broker: NewBroker(), loc: loc}, nil
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheFor(http.FileServerFS(sub), 3600)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		v, d := Version()
		fmt.Fprintf(w, `{"ok":true,"version":%q,"date":%q}`, v, d)
	})
	mux.HandleFunc("GET /media/{name}", a.media)
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /login", a.login)
	mux.HandleFunc("POST /logout", a.logout)
	mux.HandleFunc("GET /{$}", a.auth(a.home))
	mux.HandleFunc("GET /g/{id}", a.auth(a.group))
	mux.HandleFunc("GET /g/{id}/older", a.auth(a.older))
	mux.HandleFunc("POST /g/{id}/messages", a.auth(a.post))
	mux.HandleFunc("POST /g/{id}/read", a.auth(a.read))
	mux.HandleFunc("GET /g/{id}/info", a.auth(a.info))
	mux.HandleFunc("POST /g/{id}/join", a.auth(a.join))
	mux.HandleFunc("POST /g/{id}/leave", a.auth(a.leave))
	mux.HandleFunc("GET /new", a.auth(a.newGroup))
	mux.HandleFunc("POST /groups", a.auth(a.createGroup))
	mux.HandleFunc("GET /partials/groups", a.auth(a.groupList))
	mux.HandleFunc("GET /events", a.auth(a.events))
	return securityHeaders(sameOrigin(mux))
}

// ---- middleware -----------------------------------------------------------

type ctxKey struct{}

func (a *App) auth(h func(http.ResponseWriter, *http.Request, User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.currentUser(r)
		if !ok {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/login")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Method == http.MethodGet && r.URL.Path != "/events" {
				http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
				return
			}
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)), u)
	}
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		h.ServeHTTP(w, r)
	})
}

// sameOrigin rejects cross-site state-changing requests (CSRF). Session cookies are also SameSite=Lax.
func sameOrigin(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			origin := r.Header.Get("Origin")
			if origin == "" {
				origin = r.Header.Get("Referer")
			}
			if origin != "" {
				if u, err := url.Parse(origin); err != nil || u.Host != r.Host {
					http.Error(w, "cross-site request blocked", http.StatusForbidden)
					return
				}
			}
		}
		h.ServeHTTP(w, r)
	})
}

func cacheFor(h http.Handler, seconds int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(seconds))
		h.ServeHTTP(w, r)
	})
}

// ---- sessions ---------------------------------------------------------------

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func (a *App) sign(payload string) string {
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

func (a *App) setSession(w http.ResponseWriter, r *http.Request, uid int64) {
	exp := time.Now().Add(30 * 24 * time.Hour).Unix()
	payload := fmt.Sprintf("%d.%d", uid, exp)
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: payload + "." + a.sign(payload), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		MaxAge: 30 * 24 * 3600,
	})
}

func (a *App) currentUser(r *http.Request) (User, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return User{}, false
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 {
		return User{}, false
	}
	payload := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(a.sign(payload)), []byte(parts[2])) {
		return User{}, false
	}
	exp, _ := strconv.ParseInt(parts[1], 10, 64)
	if time.Now().Unix() > exp {
		return User{}, false
	}
	uid, _ := strconv.ParseInt(parts[0], 10, 64)
	u, err := a.st.User(uid)
	return u, err == nil
}

// ---- handlers -----------------------------------------------------------------

func (a *App) render(w http.ResponseWriter, r *http.Request, c interface {
	Render(context.Context, io.Writer) error
}) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := c.Render(r.Context(), w); err != nil {
		log.Printf("render: %v", err)
	}
}

func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	users, err := a.st.DemoUsers()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	a.render(w, r, LoginPage(users, safeNext(r.URL.Query().Get("next")), r.URL.Query().Get("err")))
}

var handleRe = regexp.MustCompile(`[^a-z0-9]+`)

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	next := safeNext(r.FormValue("next"))
	var uid int64
	if id, err := strconv.ParseInt(r.FormValue("user_id"), 10, 64); err == nil && id > 0 {
		u, err := a.st.User(id)
		if err != nil || !u.Demo {
			http.Redirect(w, r, "/login?err=unknown", http.StatusSeeOther)
			return
		}
		uid = u.ID
	} else {
		name := strings.TrimSpace(r.FormValue("name"))
		if name == "" || utf8.RuneCountInString(name) > 40 {
			http.Redirect(w, r, "/login?err=name", http.StatusSeeOther)
			return
		}
		handle := strings.Trim(handleRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
		handle = fmt.Sprintf("%s-%s", firstNonEmpty(handle, "guest"), hex.EncodeToString(randomBytes(3)))
		id, err := a.st.CreateUser(name, handle, palette[int(randomBytes(1)[0])%len(palette)], "Külaline", false)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		uid = id
		// New guests join the two busiest demo groups so there is something to see.
		if gs, err := a.st.Groups(0, "", true); err == nil {
			for i, g := range gs {
				if i >= 2 {
					break
				}
				_ = a.st.AddMember(g.ID, uid, "member", time.Now())
			}
		}
	}
	a.setSession(w, r, uid)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func safeNext(n string) string {
	if n == "" || !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") || strings.HasPrefix(n, "/login") {
		return "/"
	}
	return n
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *App) home(w http.ResponseWriter, r *http.Request, u User) {
	groups, err := a.st.Groups(u.ID, "", true)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	a.render(w, r, AppPage(a.view(u), groups, nil))
}

func (a *App) groupID(w http.ResponseWriter, r *http.Request) (Group, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return Group{}, false
	}
	g, err := a.st.Group(id)
	if err != nil {
		http.NotFound(w, r)
		return Group{}, false
	}
	return g, true
}

func (a *App) chatData(u User, g Group) (*ChatData, error) {
	msgs, err := a.st.Messages(g.ID, 0, pageSize)
	if err != nil {
		return nil, err
	}
	members, err := a.st.Members(g.ID)
	if err != nil {
		return nil, err
	}
	g.IsMember = a.st.IsMember(g.ID, u.ID)
	cd := &ChatData{Group: g, Messages: msgs, Members: members, HasMore: len(msgs) == pageSize}
	if g.IsMember {
		a.st.MarkRead(g.ID, u.ID)
	}
	return cd, nil
}

func (a *App) group(w http.ResponseWriter, r *http.Request, u User) {
	g, ok := a.groupID(w, r)
	if !ok {
		return
	}
	cd, err := a.chatData(u, g)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "chat" {
		a.render(w, r, ChatPane(a.view(u), cd))
		return
	}
	groups, err := a.st.Groups(u.ID, "", true)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	a.render(w, r, AppPage(a.view(u), groups, cd))
}

func (a *App) older(w http.ResponseWriter, r *http.Request, u User) {
	g, ok := a.groupID(w, r)
	if !ok {
		return
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	msgs, err := a.st.Messages(g.ID, before, pageSize)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	a.render(w, r, OlderMessages(a.view(u), g.ID, msgs, len(msgs) == pageSize))
}

var allowedMedia = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp",
	"video/mp4": ".mp4", "video/webm": ".webm", "video/quicktime": ".mov",
}

func (a *App) post(w http.ResponseWriter, r *http.Request, u User) {
	g, ok := a.groupID(w, r)
	if !ok {
		return
	}
	if !a.st.IsMember(g.ID, u.ID) {
		jsonErr(w, http.StatusForbidden, "Liitu grupiga, et kirjutada.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			jsonErr(w, http.StatusRequestEntityTooLarge, "Fail on liiga suur (max 50 MB).")
			return
		}
		_ = r.ParseForm()
	}
	body := strings.TrimSpace(r.FormValue("body"))
	if utf8.RuneCountInString(body) > maxBodyRunes {
		jsonErr(w, http.StatusBadRequest, "Sõnum on liiga pikk.")
		return
	}
	msg := Message{GroupID: g.ID, UserID: u.ID, Kind: "text", Body: body}
	if r.MultipartForm != nil {
		if fhs := r.MultipartForm.File["file"]; len(fhs) > 0 {
			name, mime, err := a.saveUpload(fhs[0].Open)
			if err != nil {
				jsonErr(w, http.StatusBadRequest, err.Error())
				return
			}
			msg.Media, msg.Mime = name, mime
			msg.Kind = "image"
			if strings.HasPrefix(mime, "video/") {
				msg.Kind = "video"
			}
		}
	}
	if msg.Kind == "text" && body == "" {
		jsonErr(w, http.StatusBadRequest, "Tühja sõnumit ei saa saata.")
		return
	}
	saved, err := a.st.AddMessage(msg)
	if err != nil {
		jsonErr(w, 500, err.Error())
		return
	}
	a.st.MarkRead(g.ID, u.ID)
	a.broker.Publish(saved)
	var buf bytes.Buffer
	_ = MessageBubble(a.view(u), saved, true).Render(r.Context(), &buf)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"id": saved.ID, "group_id": g.ID, "html": buf.String()})
}

func (a *App) saveUpload(open func() (multipartFile, error)) (string, string, error) {
	f, err := open()
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	mime := http.DetectContentType(head[:n])
	if mime == "application/octet-stream" && n > 12 && string(head[4:8]) == "ftyp" {
		mime = "video/mp4"
		if string(head[8:10]) == "qt" {
			mime = "video/quicktime"
		}
	}
	ext, ok := allowedMedia[mime]
	if !ok {
		return "", "", fmt.Errorf("Lubatud on pildid (JPG, PNG, GIF, WebP) ja videod (MP4, WebM, MOV).")
	}
	name := hex.EncodeToString(randomBytes(12)) + ext
	dst, err := os.OpenFile(filepath.Join(a.mediaDir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", "", err
	}
	defer dst.Close()
	if _, err := dst.Write(head[:n]); err != nil {
		return "", "", err
	}
	if _, err := io.Copy(dst, io.LimitReader(f, maxUploadBytes)); err != nil {
		return "", "", err
	}
	return name, mime, nil
}

func jsonErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (a *App) read(w http.ResponseWriter, r *http.Request, u User) {
	if g, ok := a.groupID(w, r); ok {
		a.st.MarkRead(g.ID, u.ID)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *App) info(w http.ResponseWriter, r *http.Request, u User) {
	g, ok := a.groupID(w, r)
	if !ok {
		return
	}
	members, err := a.st.Members(g.ID)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	media, err := a.st.Media(g.ID)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	g.IsMember = a.st.IsMember(g.ID, u.ID)
	a.render(w, r, GroupInfo(a.view(u), g, members, media))
}

func (a *App) join(w http.ResponseWriter, r *http.Request, u User) {
	g, ok := a.groupID(w, r)
	if !ok {
		return
	}
	if !a.st.IsMember(g.ID, u.ID) {
		_ = a.st.AddMember(g.ID, u.ID, "member", time.Now())
		m, err := a.st.AddMessage(Message{GroupID: g.ID, Kind: "system", Body: u.Name + " liitus grupiga"})
		if err == nil {
			a.broker.Publish(m)
		}
	}
	http.Redirect(w, r, fmt.Sprintf("/g/%d", g.ID), http.StatusSeeOther)
}

func (a *App) leave(w http.ResponseWriter, r *http.Request, u User) {
	g, ok := a.groupID(w, r)
	if !ok {
		return
	}
	if a.st.IsMember(g.ID, u.ID) {
		_ = a.st.RemoveMember(g.ID, u.ID)
		if m, err := a.st.AddMessage(Message{GroupID: g.ID, Kind: "system", Body: u.Name + " lahkus grupist"}); err == nil {
			a.broker.Publish(m)
		}
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) newGroup(w http.ResponseWriter, r *http.Request, u User) {
	users, err := a.st.AllUsers()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	a.render(w, r, NewGroupForm(a.view(u), users))
}

var emojiChoices = []string{"💬", "🏃", "🏡", "🏖️", "🥏", "🎒", "📚", "🌲", "🎉", "⚽", "🎵", "🍲"}

func (a *App) createGroup(w http.ResponseWriter, r *http.Request, u User) {
	_ = r.ParseForm()
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" || utf8.RuneCountInString(name) > 60 {
		http.Error(w, "Grupi nimi on kohustuslik (kuni 60 märki).", http.StatusBadRequest)
		return
	}
	emoji := r.FormValue("emoji")
	valid := false
	for _, e := range emojiChoices {
		valid = valid || e == emoji
	}
	if !valid {
		emoji = "💬"
	}
	desc := r.FormValue("description")
	if utf8.RuneCountInString(desc) > 300 {
		desc = string([]rune(desc)[:300])
	}
	gid, err := a.st.CreateGroup(name, desc, emoji, palette[int(randomBytes(1)[0])%len(palette)], u.ID, time.Now())
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	_ = a.st.AddMember(gid, u.ID, "admin", time.Now())
	for _, v := range r.Form["members"] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil && id != u.ID {
			if _, err := a.st.User(id); err == nil {
				_ = a.st.AddMember(gid, id, "member", time.Now())
			}
		}
	}
	m, _ := a.st.AddMessage(Message{GroupID: gid, Kind: "system", Body: fmt.Sprintf("%s lõi grupi „%s”", u.Name, name)})
	a.broker.Publish(m)
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", fmt.Sprintf("/g/%d", gid))
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/g/%d", gid), http.StatusSeeOther)
}

func (a *App) groupList(w http.ResponseWriter, r *http.Request, u User) {
	groups, err := a.st.Groups(u.ID, strings.TrimSpace(r.URL.Query().Get("q")), true)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	active, _ := strconv.ParseInt(r.URL.Query().Get("active"), 10, 64)
	a.render(w, r, GroupList(a.view(u), groups, active))
}

func (a *App) events(w http.ResponseWriter, r *http.Request, u User) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	ch := a.broker.Subscribe(u.ID)
	defer a.broker.Unsubscribe(ch)
	fmt.Fprint(w, "retry: 3000\n: hello\n\n")
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	v := a.view(u)
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case m, ok := <-ch:
			if !ok {
				return
			}
			if !a.st.IsMember(m.GroupID, u.ID) {
				continue
			}
			var buf bytes.Buffer
			_ = MessageBubble(v, m, true).Render(r.Context(), &buf)
			b, _ := json.Marshal(map[string]any{"id": m.ID, "group_id": m.GroupID, "mine": m.UserID == u.ID, "html": buf.String()})
			fmt.Fprintf(w, "event: msg\ndata: %s\n\n", b)
			fl.Flush()
		}
	}
}

var mediaNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,120}$`)

func (a *App) media(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !mediaNameRe.MatchString(name) || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(a.mediaDir, name)) // handles Range requests for video seeking
}
