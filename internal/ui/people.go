package ui

import (
	"fmt"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// User is someone's handle, "@name": magenta, or in st when given (a
// conversation colours each author by role).
func User(name string, st ...lipgloss.Style) Seg {
	if len(st) > 0 {
		return S("@"+name, st[0])
	}
	return S("@"+name, FgS(Magenta))
}

// Reviewers is who has reviewed, or been asked to, each with a mark for where
// they are. The ones that don't fit in w are counted at the end.
func Reviewers(rs []gh.Reviewer, w int) Line {
	var l Line
	for i, r := range rs {
		one := Line{reviewerMark(r), Gap(1), User(r.Name)}
		if r.Team {
			one[2] = S(r.Name, FgS(Magenta))
		}
		if i > 0 {
			one = append(Line{Gap(3)}, one...)
		}
		more := S(fmt.Sprintf("   +%d", len(rs)-i), Dim)
		room := w
		if i < len(rs)-1 { // and the count of the rest, if they don't fit
			room -= ansi.StringWidth(more.Text)
		}
		if l.Width()+one.Width() > room {
			return append(l, more)
		}
		l = append(l, one...)
	}
	return l
}

func reviewerMark(r gh.Reviewer) Seg {
	switch {
	case r.Stale:
		return S("↻", FgS(Yellow))
	case r.State == gh.ReviewCommented:
		return S("💬", Plain)
	case r.State == "":
		return S("◌", FgS(Yellow))
	}
	return ReviewBadges[r.State].Seg()
}

// Diffstat is lines added and deleted: green "+12", red "-3". Dimmed, it's
// one grey "+12 -3", for something already dealt with.
func Diffstat(add, del int, dimmed ...bool) Line {
	if len(dimmed) > 0 && dimmed[0] {
		return L(S(fmt.Sprintf("+%d -%d", add, del), Dim))
	}
	return L(S(fmt.Sprintf("+%d", add), FgS(Green)), S(" ", Dim), S(fmt.Sprintf("-%d", del), FgS(Red)))
}

// Age is how long ago t was, dimmed: "3h". Pad adds a space either side,
// for a cell at a row's right edge.
func Age(t time.Time, pad ...bool) Line {
	if len(pad) > 0 && pad[0] {
		return L(S(" "+Ago(t)+" ", Dim))
	}
	return L(S(Ago(t), Dim))
}

// Duration is how long something took, to the second: "49s", "1m 31s",
// "2h 5m". Zero is "".
func Duration(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d <= 0:
		return ""
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}
