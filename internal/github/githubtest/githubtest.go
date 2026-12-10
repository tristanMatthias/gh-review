// Package githubtest is a fake GitHub for tests: a *github.Client whose
// requests are answered from recorded fixtures in testdata.
package githubtest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	gh "github.com/tristanmatthias/gh-review/internal/github"
)

// Server answers GraphQL and REST requests from testdata fixtures and
// records what was asked. A GraphQL request is served from
// testdata/<Operation>.json, or testdata/<Operation>-<role>.json when the
// search query names a role (author / review-requested / involves).
type Server struct {
	t        *testing.T
	mu       sync.Mutex
	requests []Request
	// Fail maps a search role (author / review-requested / involves) or
	// "diff" to an HTTP status to return instead of the fixture.
	Fail map[string]int
	// Diff is the body served for a pull request's diff.
	Diff string
}

// Request is one GraphQL request the client sent.
type Request struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

var opName = regexp.MustCompile(`^(?:query|mutation)\s+(\w+)`)

func (f *Server) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Authorization") != "token test-token" {
		f.t.Errorf("missing auth header on %s", r.URL)
	}
	if strings.HasSuffix(r.URL.Path, "/graphql") {
		return f.graphql(r)
	}
	if strings.Contains(r.URL.Path, "/pulls/") {
		if code := f.Fail["diff"]; code != 0 {
			return respond(code, `{"message":"Not Found"}`, r), nil
		}
		return respond(200, f.Diff, r), nil
	}
	switch { // checks: nothing ran
	case strings.HasSuffix(r.URL.Path, "/actions/runs"):
		return respond(200, `{"workflow_runs":[]}`, r), nil
	case strings.HasSuffix(r.URL.Path, "/check-runs"):
		return respond(200, `{"check_runs":[]}`, r), nil
	case strings.HasSuffix(r.URL.Path, "/statuses"):
		return respond(200, `[]`, r), nil
	}
	f.t.Errorf("unexpected request %s %s", r.Method, r.URL)
	return respond(404, `{}`, r), nil
}

func (f *Server) graphql(r *http.Request) (*http.Response, error) {
	var req Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()

	m := opName.FindStringSubmatch(req.Query)
	if m == nil {
		f.t.Fatalf("no operation name in %q", req.Query)
	}
	name := m[1]
	if strings.HasPrefix(req.Query, "mutation") {
		return respond(200, `{"data":{}}`, r), nil
	}
	if q, ok := req.Variables["query"].(string); ok {
		for _, role := range []string{"author", "review-requested", "involves"} {
			if strings.Contains(q, role+":@me") && !strings.Contains(q, "-"+role+":@me") {
				if code := f.Fail[role]; code != 0 {
					return respond(code, `{"message":"boom"}`, r), nil
				}
				name += "-" + role
				break
			}
		}
	}
	body := `{"data":{"search":{"nodes":[]}}}` // no fixture: an empty search
	if b, err := os.ReadFile(filepath.Join(dir(), "testdata", name+".json")); err == nil {
		body = string(b)
	}
	return respond(200, body, r), nil
}

func respond(code int, body string, req *http.Request) *http.Response {
	return &http.Response{
		StatusCode: code,
		Status:     http.StatusText(code),
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(bytes.NewBufferString(body)),
		Request:    req,
	}
}

// Mutations are the mutations sent so far.
func (f *Server) Mutations() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Request
	for _, r := range f.requests {
		if strings.HasPrefix(r.Query, "mutation") {
			out = append(out, r)
		}
	}
	return out
}

// Requests are all GraphQL requests sent so far.
func (f *Server) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.requests...)
}

// New returns a client wired to a fresh fake server.
func New(t *testing.T) (*gh.Client, *Server) {
	t.Helper()
	t.Setenv("GH_REVIEW_STATE_DIR", t.TempDir()) // settings and read markers stay out of the real config
	f := &Server{t: t, Fail: map[string]int{}, Diff: defaultDiff}
	c, err := gh.NewWithOptions(api.ClientOptions{Host: "github.com", AuthToken: "test-token", Transport: f})
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(file)
}

// defaultDiff matches the Detail fixture: main.go has a thread on line 10.
const defaultDiff = `diff --git a/main.go b/main.go
index 1111111..2222222 100644
--- a/main.go
+++ b/main.go
@@ -6,7 +6,8 @@ import "fmt"
 func main() {
 	a := 1
 	b := 2
-	fmt.Println(a + b)
+	sum := a + b
+	fmt.Println("sum:", sum)
 	return
 }
 
diff --git a/go.mod b/go.mod
index 3333333..4444444 100644
--- a/go.mod
+++ b/go.mod
@@ -1,3 +1,3 @@
 module example.com/x
 
-go 1.26
+go 1.27
`
