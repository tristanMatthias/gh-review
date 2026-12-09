package github

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
)

// fakeGitHub answers GraphQL and REST requests from testdata fixtures and
// records what was asked. A GraphQL request is served from
// testdata/<Operation>.json, or testdata/<Operation>-<role>.json when the
// search query names a role (author / review-requested / involves).
type fakeGitHub struct {
	t        *testing.T
	mu       sync.Mutex
	requests []gqlRequest
	fail     map[string]int // operation or role → HTTP status to return
	diff     string
}

type gqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

var opName = regexp.MustCompile(`^(?:query|mutation)\s+(\w+)`)

func (f *fakeGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Authorization") != "token test-token" {
		f.t.Errorf("missing auth header on %s", r.URL)
	}
	if strings.HasSuffix(r.URL.Path, "/graphql") {
		return f.graphql(r)
	}
	if strings.Contains(r.URL.Path, "/pulls/") {
		if code := f.fail["diff"]; code != 0 {
			return respond(code, `{"message":"Not Found"}`, r), nil
		}
		return respond(200, f.diff, r), nil
	}
	f.t.Errorf("unexpected request %s %s", r.Method, r.URL)
	return respond(404, `{}`, r), nil
}

func (f *fakeGitHub) graphql(r *http.Request) (*http.Response, error) {
	var req gqlRequest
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
				if code := f.fail[role]; code != 0 {
					return respond(code, `{"message":"boom"}`, r), nil
				}
				name += "-" + role
				break
			}
		}
	}
	body := `{"data":{"search":{"nodes":[]}}}` // no fixture: an empty search
	if b, err := os.ReadFile(filepath.Join("testdata", name+".json")); err == nil {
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

func (f *fakeGitHub) mutations() []gqlRequest {
	var out []gqlRequest
	for _, r := range f.requests {
		if strings.HasPrefix(r.Query, "mutation") {
			out = append(out, r)
		}
	}
	return out
}

func newFake(t *testing.T) (*Client, *fakeGitHub) {
	t.Helper()
	f := &fakeGitHub{t: t, fail: map[string]int{}}
	c, err := newClient(api.ClientOptions{Host: "github.com", AuthToken: "test-token", Transport: f})
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}
