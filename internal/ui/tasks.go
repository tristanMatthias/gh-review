package ui

import (
	"errors"
	"sync"
)

// TaskSaver saves ticked tasks one at a time: each is a change to a whole
// text, so two at once would undo one another.
type TaskSaver struct {
	mu, saving sync.Mutex
	want       map[string]bool // as last set, by text and line
}

// Save returns what sets a task of text id, to run in the background. It
// changes the text as it is by then (load), so nobody's edits are lost, and
// to what was last asked, which it returns.
func (t *TaskSaver) Save(id string, p MarkdownPart, on bool, load func(id string) (string, error), save func(id, body string) error) func() (bool, error) {
	key := id + " " + p.Key()
	t.mu.Lock()
	if t.want == nil {
		t.want = map[string]bool{}
	}
	t.want[key] = on
	t.mu.Unlock()
	return func() (bool, error) {
		t.saving.Lock()
		defer t.saving.Unlock()
		t.mu.Lock()
		on := t.want[key] // changed your mind while the last one was saving
		t.mu.Unlock()
		now, err := load(id)
		if err != nil {
			return on, err
		}
		next, ok := SetTask(now, p, on)
		switch {
		case !ok:
			return on, errors.New("that task has changed on GitHub: R to refresh")
		case next != now:
			return on, save(id, next)
		}
		return on, nil
	}
}
