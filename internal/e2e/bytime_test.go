package e2e

import (
	"strings"
	"testing"
)

// T lists the inbox's comments newest first, each with its pull request.
func TestInboxByTime(t *testing.T) {
	dir := t.TempDir()
	s := Start(t, dir)
	s.Press("I")
	s.Contains("▾ web#240")
	s.Press("T")
	s.Lacks("▾", "└─")
	s.Contains("web#240 AddressForm.tsx", "api#412 routes.go", "12 to do", "T by pull request")
	last := -1
	for _, want := range []string{"Good point, added", "that works. Please add", "Mobile still sends", "Requests with no"} {
		i := strings.Index(s.View(), want)
		if i <= last {
			t.Errorf("%q isn't in order", want)
		}
		last = i
	}
	s.Press("g", "x") // done: off the list
	s.Lacks("Good point, added")
	s.Press("J", "v") // and runs of them
	s.Contains("2 viewed")

	s = Start(t, dir) // remembered
	s.Press("I")
	s.Contains("T by pull request")
	s.Press("T")
	s.Contains("▾ api#412")
}
