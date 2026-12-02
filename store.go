package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store wraps the SQLite database. All data in a demo deployment is synthetic.
type Store struct{ db *sql.DB }

type User struct {
	ID     int64
	Name   string
	Handle string
	Color  string
	About  string
	Demo   bool // seeded persona (can be picked on the sign-in screen)
}

type Group struct {
	ID          int64
	Name        string
	Description string
	Emoji       string
	Color       string
	CreatedBy   int64
	CreatedAt   time.Time
	// list-view extras
	LastText   string
	LastAuthor string
	LastAt     time.Time
	Unread     int
	Members    int
	IsMember   bool
}

type Member struct {
	User
	Role     string
	JoinedAt time.Time
}

type Message struct {
	ID        int64
	GroupID   int64
	UserID    int64
	Author    string
	Color     string
	Kind      string // text | image | video | system
	Body      string
	Media     string // file name under the media dir
	Poster    string // optional poster image for videos
	Mime      string
	CreatedAt time.Time
}

const schema = `
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  handle TEXT NOT NULL UNIQUE,
  color TEXT NOT NULL,
  about TEXT NOT NULL DEFAULT '',
  demo INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS groups (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  emoji TEXT NOT NULL DEFAULT '',
  color TEXT NOT NULL,
  created_by INTEGER REFERENCES users(id),
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS members (
  group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role TEXT NOT NULL DEFAULT 'member',
  joined_at INTEGER NOT NULL,
  last_read INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (group_id, user_id)
);
CREATE TABLE IF NOT EXISTS messages (
  id INTEGER PRIMARY KEY,
  group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  user_id INTEGER REFERENCES users(id),
  kind TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  media TEXT NOT NULL DEFAULT '',
  poster TEXT NOT NULL DEFAULT '',
  mime TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS messages_group ON messages(group_id, id);
`

func OpenStore(path string) (*Store, error) {
	dsn := path
	if path != ":memory:" {
		dsn = "file:" + path + "?_pragma=busy_timeout(5000)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: serialise writers, keeps things simple for a demo
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Empty() bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n == 0
}

func (s *Store) CreateUser(name, handle, color, about string, demo bool) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, errors.New("name required")
	}
	res, err := s.db.Exec(`INSERT INTO users(name,handle,color,about,demo,created_at) VALUES(?,?,?,?,?,?)`,
		name, handle, color, about, b2i(demo), time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) User(id int64) (User, error) {
	var u User
	var demo int
	err := s.db.QueryRow(`SELECT id,name,handle,color,about,demo FROM users WHERE id=?`, id).
		Scan(&u.ID, &u.Name, &u.Handle, &u.Color, &u.About, &demo)
	u.Demo = demo == 1
	return u, err
}

func (s *Store) DemoUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT id,name,handle,color,about,demo FROM users WHERE demo=1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var demo int
		if err := rows.Scan(&u.ID, &u.Name, &u.Handle, &u.Color, &u.About, &demo); err != nil {
			return nil, err
		}
		u.Demo = demo == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) AllUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT id,name,handle,color,about,demo FROM users ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var demo int
		if err := rows.Scan(&u.ID, &u.Name, &u.Handle, &u.Color, &u.About, &demo); err != nil {
			return nil, err
		}
		u.Demo = demo == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CreateGroup(name, desc, emoji, color string, by int64, at time.Time) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, errors.New("group name required")
	}
	res, err := s.db.Exec(`INSERT INTO groups(name,description,emoji,color,created_by,created_at) VALUES(?,?,?,?,?,?)`,
		name, strings.TrimSpace(desc), emoji, color, by, at.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) AddMember(groupID, userID int64, role string, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO members(group_id,user_id,role,joined_at) VALUES(?,?,?,?)
		ON CONFLICT(group_id,user_id) DO NOTHING`, groupID, userID, role, at.Unix())
	return err
}

func (s *Store) RemoveMember(groupID, userID int64) error {
	_, err := s.db.Exec(`DELETE FROM members WHERE group_id=? AND user_id=?`, groupID, userID)
	return err
}

func (s *Store) IsMember(groupID, userID int64) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM members WHERE group_id=? AND user_id=?`, groupID, userID).Scan(&n)
	return n > 0
}

func (s *Store) Group(id int64) (Group, error) {
	var g Group
	var at int64
	err := s.db.QueryRow(`SELECT id,name,description,emoji,color,COALESCE(created_by,0),created_at,
		(SELECT COUNT(*) FROM members m WHERE m.group_id=groups.id) FROM groups WHERE id=?`, id).
		Scan(&g.ID, &g.Name, &g.Description, &g.Emoji, &g.Color, &g.CreatedBy, &at, &g.Members)
	g.CreatedAt = time.Unix(at, 0)
	return g, err
}

// Groups lists the groups the user belongs to, newest activity first, plus
// (when discover is true) public groups they have not joined yet.
func (s *Store) Groups(userID int64, query string, discover bool) ([]Group, error) {
	q := `
SELECT g.id, g.name, g.description, g.emoji, g.color, g.created_at,
  COALESCE(lm.body,''), COALESCE(lm.kind,''), COALESCE(lu.name,''), COALESCE(lm.created_at, g.created_at),
  CASE WHEN me.user_id IS NULL THEN 0 ELSE
    (SELECT COUNT(*) FROM messages x WHERE x.group_id=g.id AND x.id>me.last_read AND COALESCE(x.user_id,0)<>?) END,
  (SELECT COUNT(*) FROM members m WHERE m.group_id=g.id),
  me.user_id IS NOT NULL
FROM groups g
LEFT JOIN members me ON me.group_id=g.id AND me.user_id=?
LEFT JOIN messages lm ON lm.id=(SELECT MAX(id) FROM messages WHERE group_id=g.id)
LEFT JOIN users lu ON lu.id=lm.user_id
WHERE (me.user_id IS NOT NULL OR ?)
  AND (?='' OR g.name LIKE '%'||?||'%' OR g.description LIKE '%'||?||'%')
ORDER BY (me.user_id IS NOT NULL) DESC, COALESCE(lm.created_at, g.created_at) DESC`
	rows, err := s.db.Query(q, userID, userID, b2i(discover), query, query, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Group
	for rows.Next() {
		var g Group
		var created, last int64
		var kind string
		var member int
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.Emoji, &g.Color, &created,
			&g.LastText, &kind, &g.LastAuthor, &last, &g.Unread, &g.Members, &member); err != nil {
			return nil, err
		}
		g.CreatedAt, g.LastAt, g.IsMember = time.Unix(created, 0), time.Unix(last, 0), member == 1
		switch kind {
		case "image":
			g.LastText = "📷 " + firstNonEmpty(g.LastText, "Foto")
		case "video":
			g.LastText = "🎬 " + firstNonEmpty(g.LastText, "Video")
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) Members(groupID int64) ([]Member, error) {
	rows, err := s.db.Query(`SELECT u.id,u.name,u.handle,u.color,u.about,u.demo,m.role,m.joined_at
		FROM members m JOIN users u ON u.id=m.user_id WHERE m.group_id=?
		ORDER BY m.role='admin' DESC, u.name`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		var demo int
		var at int64
		if err := rows.Scan(&m.ID, &m.Name, &m.Handle, &m.Color, &m.About, &demo, &m.Role, &at); err != nil {
			return nil, err
		}
		m.Demo, m.JoinedAt = demo == 1, time.Unix(at, 0)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) AddMessage(m Message) (Message, error) {
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	var uid any
	if m.UserID != 0 {
		uid = m.UserID
	}
	res, err := s.db.Exec(`INSERT INTO messages(group_id,user_id,kind,body,media,poster,mime,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		m.GroupID, uid, m.Kind, m.Body, m.Media, m.Poster, m.Mime, m.CreatedAt.Unix())
	if err != nil {
		return m, err
	}
	m.ID, _ = res.LastInsertId()
	return s.Message(m.ID)
}

const msgCols = `m.id,m.group_id,COALESCE(m.user_id,0),COALESCE(u.name,''),COALESCE(u.color,''),m.kind,m.body,m.media,m.poster,m.mime,m.created_at`

func scanMsg(sc interface{ Scan(...any) error }) (Message, error) {
	var m Message
	var at int64
	err := sc.Scan(&m.ID, &m.GroupID, &m.UserID, &m.Author, &m.Color, &m.Kind, &m.Body, &m.Media, &m.Poster, &m.Mime, &at)
	m.CreatedAt = time.Unix(at, 0)
	return m, err
}

func (s *Store) Message(id int64) (Message, error) {
	return scanMsg(s.db.QueryRow(`SELECT `+msgCols+` FROM messages m LEFT JOIN users u ON u.id=m.user_id WHERE m.id=?`, id))
}

// Messages returns up to limit messages before beforeID (0 = latest), oldest first.
func (s *Store) Messages(groupID, beforeID int64, limit int) ([]Message, error) {
	if beforeID <= 0 {
		beforeID = 1 << 62
	}
	rows, err := s.db.Query(`SELECT `+msgCols+` FROM messages m LEFT JOIN users u ON u.id=m.user_id
		WHERE m.group_id=? AND m.id<? ORDER BY m.id DESC LIMIT ?`, groupID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMsg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

func (s *Store) Media(groupID int64) ([]Message, error) {
	rows, err := s.db.Query(`SELECT `+msgCols+` FROM messages m LEFT JOIN users u ON u.id=m.user_id
		WHERE m.group_id=? AND m.kind IN ('image','video') ORDER BY m.id DESC LIMIT 60`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMsg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) MarkRead(groupID, userID int64) {
	_, _ = s.db.Exec(`UPDATE members SET last_read=(SELECT COALESCE(MAX(id),0) FROM messages WHERE group_id=?)
		WHERE group_id=? AND user_id=?`, groupID, groupID, userID)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
