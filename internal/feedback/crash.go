package feedback

import (
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"github.com/tristanmatthias/gh-review/internal/state"
	"github.com/tristanmatthias/gh-review/internal/update"
)

// Crash is gh-review going wrong so badly that it had to stop: what it
// panicked with, and where. It's offered to be sent the next time it starts.
type Crash struct {
	Value   string    `json:"value"`
	Stack   string    `json:"stack"`
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

func (c Crash) String() string { return "panic: " + c.Value + "\n\n" + c.Stack }

var crashSetting = state.Setting[*Crash]{Key: "crash", File: "feedback.json"}

// Catch, deferred, notes down a panic before letting it carry on, for Bubble
// Tea to put the terminal back. private is the names to take out of it,
// if it can say.
//
//	defer feedback.Catch(m.private)
func Catch(private func() []string) {
	r := recover()
	if r == nil {
		return
	}
	var names []string
	if private != nil {
		func() {
			defer func() { _ = recover() }() // what's gone wrong may have broken this too
			names = private()
		}()
	}
	Note(r, debug.Stack(), names)
	panic(r)
}

// Note keeps a crash for next time, with anything of yours taken out. Only
// the first is kept until it's been offered: what comes after is often
// because of it.
func Note(r any, stack []byte, private []string) {
	if crashSetting.Get(nil) != nil {
		return
	}
	crashSetting.Set(&Crash{
		Value:   Redact(fmt.Sprint(r), private),
		Stack:   Redact(strings.TrimSpace(string(stack)), private),
		Version: update.Version(),
		At:      time.Now(),
	})
}

// LastCrash is the crash that hasn't been offered yet, and forgets it: it's
// only offered once.
func LastCrash() (Crash, bool) {
	c := crashSetting.Get(nil)
	if c == nil {
		return Crash{}, false
	}
	crashSetting.Set(nil)
	return *c, true
}
