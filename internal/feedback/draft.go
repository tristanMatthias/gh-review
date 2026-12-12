package feedback

import (
	"errors"
	"fmt"
	"strings"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/state"
)

// Draft is feedback being written: kept when the box is closed, and from
// one run to the next, until it's sent.
type Draft struct {
	Kind    string            `json:"kind"`
	Title   string            `json:"title"`
	Answers map[string]string `json:"answers,omitempty"` // by Prompt.ID, for every kind
	Shared  map[string]bool   `json:"shared,omitempty"`  // facts ticked or unticked, by ID
	About   Snapshot          `json:"about"`             // where you were when you began
}

var draftSetting = state.Setting[*Draft]{Key: "draft", File: "feedback.json"}

// Saved is the draft from last time, if there's one.
func Saved() (Draft, bool) {
	d := draftSetting.Get(nil)
	if d == nil {
		return Draft{}, false
	}
	return *d, true
}

// Save keeps it for next time; an empty one is forgotten.
func (d Draft) Save() {
	if d.Empty() {
		draftSetting.Set(nil)
		return
	}
	draftSetting.Set(&d)
}

// Empty is whether nothing's been written.
func (d Draft) Empty() bool {
	if strings.TrimSpace(d.Title) != "" {
		return false
	}
	for _, a := range d.Answers {
		if strings.TrimSpace(a) != "" {
			return false
		}
	}
	return true
}

// Of is the kind it is.
func (d Draft) Of() Kind { return KindOf(d.Kind) }

// Answer is what's been written for a prompt.
func (d Draft) Answer(p Prompt) string { return d.Answers[p.ID] }

// Shares is whether the fact will be sent: it's for this kind, there's
// something to say, and it's ticked, or goes without.
func (d Draft) Shares(f Fact) bool {
	if !f.For(d.Of().ID) || f.Of(d.About) == "" {
		return false
	}
	if f.Share == Always {
		return true
	}
	on, chosen := d.Shared[f.ID]
	if !chosen {
		return f.Share == Usually
	}
	return on
}

// Choosable is the facts you can tick or untick for it, as it is.
func (d Draft) Choosable() []Fact {
	var out []Fact
	for _, f := range Facts {
		if f.Share != Always && f.For(d.Of().ID) && f.Of(d.About) != "" {
			out = append(out, f)
		}
	}
	return out
}

// Missing is what has to be written before it can be sent, if anything.
func (d Draft) Missing() error {
	if strings.TrimSpace(d.Title) == "" {
		return errors.New("it needs a title")
	}
	for _, p := range d.Of().Prompts {
		if !p.Optional && strings.TrimSpace(d.Answer(p)) == "" {
			return fmt.Errorf("%q needs an answer", p.Ask)
		}
	}
	return nil
}

// Issue is exactly what will be posted.
func (d Draft) Issue() gh.NewIssue {
	k := d.Of()
	in := gh.NewIssue{Title: k.Icon + " " + strings.TrimSpace(d.Title), Body: d.Body()}
	if k.Label != "" {
		in.Labels = []string{k.Label}
	}
	return in
}

// Body is the issue's text: each answer under its question, then what's
// sent with it, folded away.
func (d Draft) Body() string {
	var b strings.Builder
	for _, p := range d.Of().Prompts {
		if a := strings.TrimSpace(d.Answer(p)); a != "" {
			fmt.Fprintf(&b, "### %s\n\n%s\n\n", p.Ask, a)
		}
	}
	var rows, blocks []string
	for _, f := range Facts {
		if !d.Shares(f) {
			continue
		}
		v := f.Of(d.About)
		if f.Block {
			blocks = append(blocks, fmt.Sprintf("**%s**\n\n%s", f.Name, fence(v)))
		} else {
			rows = append(rows, fmt.Sprintf("| %s | %s |", f.Name, cell(v)))
		}
	}
	b.WriteString("<details>\n<summary>About gh-review and where it was</summary>\n\n")
	if len(rows) > 0 {
		b.WriteString("| | |\n|---|---|\n" + strings.Join(rows, "\n") + "\n\n")
	}
	for _, bl := range blocks {
		b.WriteString(bl + "\n\n")
	}
	b.WriteString("</details>\n\n<sub>Sent from gh-review with <kbd>!</kbd></sub>\n")
	return b.String()
}

// fence puts text in a code block that nothing in it can end.
func fence(text string) string {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	f := strings.Repeat("`", max(3, longest+1))
	return f + "text\n" + strings.TrimRight(text, "\n") + "\n" + f
}

// cell is text that fits in a table's cell.
func cell(text string) string {
	return strings.NewReplacer("|", `\|`, "\r", "", "\n", " ").Replace(text)
}
