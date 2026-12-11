package sim

import (
	"strings"
	"testing"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// Filing an issue, finding it by its words, 👍ing one, and hearing back:
// the whole of it, through the real client.
func TestIssues(t *testing.T) {
	w := New()
	c := w.Client()

	found, err := c.Similar(home, "The diff jumps to the top")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 || found[0].Number != 31 || found[0].ThumbsUp != 3 || found[0].Comments != 1 {
		t.Fatalf("found %+v", found)
	}
	if err := c.React(found[0].ID, gh.ReactThumbsUp, true); err != nil {
		t.Fatal(err)
	}
	again, _ := c.Similar(home, "diff jumps")
	if again[0].ThumbsUp != 4 || !again[0].Mine.Has(gh.ReactThumbsUp) {
		t.Fatalf("after 👍: %+v", again[0])
	}
	if none, err := c.Similar(home, "the and of"); err != nil || len(none) != 0 {
		t.Fatalf("only little words found %v (%v)", none, err)
	}

	is, err := c.FileIssue(home, gh.NewIssue{Title: "🐛 It crashed", Body: "Here's how.", Labels: []string{"bug"}})
	if err != nil {
		t.Fatal(err)
	}
	if is.Number != 48 || is.URL != "https://github.com/tristanMatthias/gh-review/issues/48" || is.ID == "" {
		t.Fatalf("filed %+v", is)
	}
	if got := w.IssueNumbered(home, 48); got == nil || got.Body != "Here's how." || len(got.Labels) != 0 {
		t.Fatalf("in the world: %+v (labels are dropped without triage)", got)
	}

	w.Happen(home, 48, "tristanMatthias", "IssueComment", "Can you send the log?")
	w.Happen(home, 48, "tristanMatthias", "LabeledEvent", "bug")
	w.Happen(home, 48, "tristanMatthias", "ClosedEvent", "")
	filed, err := c.Filed([]string{is.ID, "I_gone"})
	if err != nil {
		t.Fatal(err)
	}
	if len(filed) != 1 || filed[0].State != "CLOSED" || len(filed[0].Events) != 3 {
		t.Fatalf("filed %+v", filed)
	}
	ev := filed[0].Events
	if ev[0].Kind != gh.EventCommented || ev[0].Body != "Can you send the log?" || ev[0].Actor != "tristanMatthias" ||
		ev[1].Label != "bug" || ev[2].Kind != gh.EventClosed || ev[2].Reason != "COMPLETED" {
		t.Fatalf("events %+v", ev)
	}

	w.Refuse = "Resource not accessible by integration"
	if _, err := c.FileIssue(home, gh.NewIssue{Title: "x"}); err == nil || !strings.Contains(err.Error(), "not accessible") {
		t.Fatalf("refused: %v", err)
	}
}
