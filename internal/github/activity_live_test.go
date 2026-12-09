package github

import (
	"os"
	"testing"
	"time"
)

func TestLiveActivity(t *testing.T) {
	if os.Getenv("GH_LIVE") == "" {
		t.Skip("set GH_LIVE=1")
	}
	c, _ := New()
	start := time.Now()
	acts, err := c.Activity()
	if err != nil {
		t.Fatal(err)
	}
	bots := 0
	for _, a := range acts {
		if a.IsBot {
			bots++
		}
	}
	t.Logf("activities=%d bots=%d in %s", len(acts), bots, time.Since(start).Round(time.Millisecond))
	for _, a := range acts[:min(5, len(acts))] {
		t.Logf("%s#%d %d @%s bot=%v %s", a.PR.Repo, a.PR.Number, a.Kind, a.Author, a.IsBot, a.At.Format(time.Kitchen))
	}
}
