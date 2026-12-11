package store

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	gh "github.com/tristanmatthias/gh-review/internal/github"
	"github.com/tristanmatthias/gh-review/internal/state"
)

// Issues: the ones you've filed, remembered from one run to the next so
// what happens on them can be shown; and searches for ones like what you're
// about to file.

// filedSetting is the IDs of the issues you've filed, newest last.
var filedSetting = state.Setting[[]string]{Key: "filed", File: "feedback.json"}

// keepFiled is how many filed issues are followed: the newest.
const keepFiled = 50

// keepSearches is how many searches for issues are kept.
const keepSearches = 20

// filed is what fetches the issues with these IDs.
func (s *Store) filed(ids []string) func() ([]gh.Issue, error) {
	ids = slices.Clone(ids)
	return func() ([]gh.Issue, error) { return s.GH.Filed(ids) }
}

// FiledIDs is the issues you've filed that are followed, oldest first.
func (s *Store) FiledIDs() []string { return filedSetting.Get(nil) }

// Similar is the open issues on repo like title, as you type it: one
// search for the words that matter in it, however it's worded.
func (s *Store) Similar(repo, title string) *Query[[]gh.Issue] {
	words := gh.SearchWords(title)
	return s.searches.get(repo+" "+strings.Join(words, " "), func() *Query[[]gh.Issue] {
		return query(0, func() ([]gh.Issue, error) { return s.GH.Similar(repo, title) })
	})
}

// FileIssue returns the work of filing an issue, to run in the background: it
// gives the issue, and what remembers it here, for Update to run.
func (s *Store) FileIssue(repo string, in gh.NewIssue) func() (gh.Issue, tea.Cmd, error) {
	return func() (gh.Issue, tea.Cmd, error) {
		is, err := s.GH.FileIssue(repo, in)
		if err != nil {
			return gh.Issue{}, nil, err
		}
		return is, func() tea.Msg { return doMsg{func() tea.Cmd { return s.remember(is) }} }, nil
	}
}

// remember follows an issue you've filed, from now on.
func (s *Store) remember(is gh.Issue) tea.Cmd {
	ids := append(slices.DeleteFunc(s.FiledIDs(), func(id string) bool { return id == is.ID }), is.ID)
	ids = ids[max(0, len(ids)-keepFiled):]
	filedSetting.Set(ids)
	s.Filed.fetch = s.filed(ids)
	return s.Filed.Invalidate()
}

// Upvote 👍s an issue, or takes yours back, wherever it's shown.
func (s *Store) Upvote(is gh.Issue, on bool, done string) tea.Cmd {
	change := func(all []gh.Issue) []gh.Issue {
		out := slices.Clone(all)
		for i := range out {
			if x := &out[i]; x.ID == is.ID && x.Mine.Has(gh.ReactThumbsUp) != on {
				if on {
					x.Mine, x.ThumbsUp = append(slices.Clone(x.Mine), gh.ReactThumbsUp), x.ThumbsUp+1
				} else {
					x.Mine, x.ThumbsUp = slices.DeleteFunc(slices.Clone(x.Mine), func(r gh.Reaction) bool { return r == gh.ReactThumbsUp }), x.ThumbsUp-1
				}
			}
		}
		return out
	}
	edits := []Edit{s.Filed.Edit(change)}
	for _, q := range s.searches.items {
		edits = append(edits, q.it.Edit(change))
	}
	return s.Write(func() error { return s.GH.React(is.ID, gh.ReactThumbsUp, on) }, said(done), edits...)
}
