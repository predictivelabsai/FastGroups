package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// View carries per-request rendering context.
type View struct {
	Me      User
	Version string
	Loc     *time.Location
	Now     time.Time
}

type ChatData struct {
	Group    Group
	Messages []Message
	Members  []Member
	HasMore  bool
}

func (a *App) view(u User) View {
	return View{Me: u, Version: VersionLabel(), Loc: a.loc, Now: time.Now().In(a.loc)}
}

func initials(name string) string {
	var out []rune
	for _, f := range strings.Fields(name) {
		for _, r := range f {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out = append(out, unicode.ToUpper(r))
				break
			}
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

func (v View) clock(t time.Time) string { return t.In(v.Loc).Format("15:04") }

var etMonths = []string{"jaan", "veebr", "märts", "apr", "mai", "juuni", "juuli", "aug", "sept", "okt", "nov", "dets"}
var etDays = []string{"pühapäev", "esmaspäev", "teisipäev", "kolmapäev", "neljapäev", "reede", "laupäev"}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// listTime is the WhatsApp-style timestamp in the group list.
func (v View) listTime(t time.Time) string {
	t = t.In(v.Loc)
	switch {
	case sameDay(t, v.Now):
		return t.Format("15:04")
	case sameDay(t, v.Now.AddDate(0, 0, -1)):
		return "eile"
	case v.Now.Sub(t) < 6*24*time.Hour:
		return etDays[t.Weekday()]
	default:
		return t.Format("02.01.06")
	}
}

func (v View) dayLabel(t time.Time) string {
	t = t.In(v.Loc)
	switch {
	case sameDay(t, v.Now):
		return "Täna"
	case sameDay(t, v.Now.AddDate(0, 0, -1)):
		return "Eile"
	case v.Now.Sub(t) < 6*24*time.Hour:
		return strings.ToUpper(etDays[t.Weekday()][:1]) + etDays[t.Weekday()][1:]
	default:
		return fmt.Sprintf("%d. %s %d", t.Day(), etMonths[t.Month()-1], t.Year())
	}
}

func (v View) newDay(msgs []Message, i int) bool {
	return i == 0 || !sameDay(msgs[i].CreatedAt.In(v.Loc), msgs[i-1].CreatedAt.In(v.Loc))
}

// showAuthor: like WhatsApp, only the first bubble in a run from the same person shows the name.
func showAuthor(msgs []Message, i int) bool {
	if i == 0 {
		return true
	}
	p := msgs[i-1]
	return p.UserID != msgs[i].UserID || p.Kind == "system" || msgs[i].CreatedAt.Sub(p.CreatedAt) > 10*time.Minute
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func memberNames(ms []Member, me int64) string {
	var names []string
	for _, m := range ms {
		if m.ID == me {
			continue
		}
		names = append(names, strings.Fields(m.Name)[0])
	}
	s := strings.Join(names, ", ")
	if len(ms) > 0 {
		for _, m := range ms {
			if m.ID == me {
				s += ", sina"
				break
			}
		}
	}
	return strings.TrimPrefix(s, ", ")
}

func mediaURL(name string) string { return "/media/" + name }

func idStr(id int64) string { return fmt.Sprint(id) }

func pageTitle(cd *ChatData) string {
	if cd == nil {
		return "FastGroups"
	}
	return cd.Group.Name + " · FastGroups"
}

func activeID(cd *ChatData) string {
	if cd == nil {
		return ""
	}
	return idStr(cd.Group.ID)
}

func groupIDOf(cd *ChatData) int64 {
	if cd == nil {
		return 0
	}
	return cd.Group.ID
}

func firstName(n string) string {
	if f := strings.Fields(n); len(f) > 0 {
		return f[0]
	}
	return n
}

func versionQS() string { v, _ := Version(); return v }
