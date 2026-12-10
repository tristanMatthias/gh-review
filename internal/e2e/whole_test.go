package e2e

import (
	"strings"
	"testing"
)

// f shows the file around its changes, staying on the line you're on.
func TestWholeFile(t *testing.T) {
	dir := t.TempDir()
	s := Start(t, dir)
	openFile := func() { s.Press("P", "enter", "2", "ctrl+h", "/"); s.Type("routes"); s.Press("enter", "j", "enter") }
	openFile()
	s.Contains("@@ -18,", "routes.go")
	s.Lacks("s.getCustomer", "whole file ")
	s.Press("f")
	s.Contains("whole file", "getCustomer", "func (s *Server) routes()", "s.rateLimit")
	s.Lacks("@@")
	s.Press("g", "c")
	s.Contains("GitHub only takes comments on lines in the diff")
	s.Press("]", "c", "c")
	s.Contains("Comment on internal/server/routes.go:")
	s.Press("esc", "/")
	s.Type("something went wrong") // search reaches all of it
	s.Press("enter")
	s.Contains("http.StatusInternalServerError")
	s.Press("f")
	s.Contains("@@ -18,")
	s.Lacks("http.StatusInternalServerError")

	s.Press("f", "J") // a new file is all in the diff already
	s = Start(t, dir) // remembered
	openFile()
	s.Contains("getCustomer")
	s.Press("s")
	s.Contains("getCustomer")
}

// A file that isn't the diff's any more shows the diff, and says so.
func TestWholeFileChanged(t *testing.T) {
	s := Start(t, t.TempDir())
	s.Press("P", "enter", "2", "ctrl+h", "/")
	s.Type("routes")
	s.Press("enter", "j", "enter")
	f := &s.World.PRs[0].Files[1]
	f.Patch = strings.Replace(f.Patch, "middleware.Recoverer", "recoverer", 1)
	s.Press("f")
	s.Contains("it has changed since the diff", "@@ -18,")
}
