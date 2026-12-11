package github

import (
	"cmp"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/browser"
	graphql "github.com/cli/shurcooL-graphql"
)

// Client reuses the gh CLI's host + token resolution (keyring, GH_TOKEN, …).
type Client struct {
	gql    *api.GraphQLClient
	diff   *api.RESTClient
	rest   *api.RESTClient // JSON, and job logs
	raw    *api.RESTClient // files
	http   *http.Client    // when the whole of an error is wanted
	base   string          // of the REST API, for http
	viewer func() (string, error)
	name   func() (string, error)

	wrote, marked atomic.Int64 // changes made so far
	reviewed      sync.Map     // pull request ID → when you last did
}

func New() (*Client, error) {
	c, err := NewWithOptions(api.ClientOptions{})
	if err != nil {
		return nil, fmt.Errorf("gh auth: %w (try `gh auth login`)", err)
	}
	return c, nil
}

// NewWithOptions builds a client from explicit options; tests pass a fake
// Transport, AuthToken and Host so no gh config is needed.
func NewWithOptions(opts api.ClientOptions) (*Client, error) {
	plain, err := api.NewHTTPClient(opts)
	if err != nil {
		return nil, err
	}
	gql, err := api.NewGraphQLClient(opts)
	if err != nil {
		return nil, err
	}
	rest, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, err
	}
	opts.Headers = map[string]string{"Accept": "application/vnd.github.v3.diff"}
	diff, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, err
	}
	opts.Headers = map[string]string{"Accept": "application/vnd.github.raw+json"}
	raw, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, err
	}
	c := &Client{gql: gql, diff: diff, rest: rest, raw: raw, http: plain, base: restBase(cmp.Or(opts.Host, defaultHost()))}
	who := sync.OnceValues(func() (viewerQuery, error) {
		var q viewerQuery
		err := c.gql.Query("Viewer", &q, nil)
		return q, err
	})
	c.viewer = func() (string, error) { q, err := who(); return q.Viewer.Login, err }
	c.name = func() (string, error) { q, err := who(); return q.Viewer.Name, err }
	return c, nil
}

// Viewer is the logged-in user's login (fetched once).
func (c *Client) Viewer() (string, error) { return c.viewer() }

// FirstName is what to call the logged-in user: the first word of their
// GitHub name, else of git's user.name, else their login.
func (c *Client) FirstName() string {
	if n, err := c.name(); err == nil && strings.TrimSpace(n) != "" {
		return strings.Fields(n)[0]
	}
	if n := GitName(); strings.TrimSpace(n) != "" {
		return strings.Fields(n)[0]
	}
	login, _ := c.viewer()
	return login
}

// GitName is git's user.name, or "" without one. Tests replace it.
var GitName = func() string {
	out, err := exec.Command("git", "config", "--get", "user.name").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Reviews lists the searches that make up the dashboard. Add a row to add a
// source of pull requests.
var Reviews = []struct {
	Role  Role
	Query string
}{
	{RoleAuthor, "is:pr is:open author:@me archived:false"},
	{RoleReviewer, "is:pr is:open review-requested:@me archived:false"}, // a team of yours counts (CODEOWNERS)
	{RoleReviewer | RoleDirect, "is:pr is:open user-review-requested:@me archived:false"},
	{RoleInvolved, "is:pr is:open involves:@me -author:@me archived:false"},
}

// PullRequests runs every Reviews search concurrently and merges the results,
// combining roles for PRs that show up in more than one search.
func (c *Client) PullRequests() ([]PullRequest, error) {
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		errs []error
		byID = map[string]*PullRequest{}
	)
	for _, src := range Reviews {
		wg.Go(func() {
			var q searchQuery
			err := c.gql.Query("Reviews", &q, map[string]any{"query": graphql.String(src.Query)})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			for _, n := range q.Search.Nodes {
				pr := n.PullRequest.toDomain()
				if prev, ok := byID[pr.ID]; ok {
					prev.Roles |= src.Role
					continue
				}
				pr.Roles = src.Role
				byID[pr.ID] = &pr
			}
		})
	}
	wg.Wait()
	if len(byID) == 0 && len(errs) > 0 {
		return nil, errs[0]
	}
	out := make([]PullRequest, 0, len(byID))
	for _, pr := range byID {
		out = append(out, *pr)
	}
	c.settleReviewed(out)
	slices.SortFunc(out, func(a, b PullRequest) int { return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(a.ID, b.ID)) }) // ID: stable on ties
	return out, nil
}

// History is a page of every pull request you've had a part in, open,
// merged or closed, the latest first.
type History struct {
	PRs   []PullRequest
	Total int    // how many there are, on every page
	Next  string // the next page, "" on the last
}

// History finds the pull requests you wrote, reviewed or were otherwise
// involved in, whose titles have words in them, if any: "@sam" finds the
// ones Sam wrote. after is the page before's Next.
func (c *Client) History(words, after string) (History, error) {
	var q historyQuery
	vars := map[string]any{"query": graphql.String(historySearch(words)), "after": (*graphql.String)(nil)}
	if after != "" {
		vars["after"] = graphql.NewString(graphql.String(after))
	}
	if err := c.gql.Query("History", &q, vars); err != nil {
		return History{}, err
	}
	h := History{Total: q.Search.IssueCount}
	if q.Search.PageInfo.HasNextPage {
		h.Next = q.Search.PageInfo.EndCursor
	}
	for _, n := range q.Search.Nodes {
		h.PRs = append(h.PRs, n.PullRequest.toDomain())
	}
	return h, nil
}

var notWord = regexp.MustCompile(`[^\p{L}\p{N}_.@-]+`)

func historySearch(words string) string {
	q := "is:pr (involves:@me OR reviewed-by:@me) archived:false sort:updated-desc"
	title := false
	for _, w := range strings.Fields(notWord.ReplaceAllString(words, " ")) {
		if who, ok := strings.CutPrefix(w, "@"); ok {
			if who = strings.Trim(who, "@."); who != "" {
				q += " author:" + who
			}
			continue
		}
		q += ` "` + w + `"` // quoted, so OR and the like are only words
		title = true
	}
	if title {
		q += " in:title"
	}
	return q
}

// Find is the pull request r names, or that what it names is on.
func (c *Client) Find(r Ref) (PullRequest, error) {
	if r.Number == 0 {
		n, err := c.pullOf(r)
		if err != nil {
			return PullRequest{}, err
		}
		r.Number = n
	}
	var q findQuery
	owner, name, _ := strings.Cut(r.Repo, "/")
	err := c.gql.Query("Find", &q, map[string]any{"owner": graphql.String(owner), "name": graphql.String(name), "number": graphql.Int(r.Number)})
	return q.Repository.PullRequest.toDomain(), err
}

// Description is a pull request's text as it is now, and whether you may
// change it.
func (c *Client) Description(id string) (body string, canEdit bool, err error) {
	var q descriptionQuery
	err = c.gql.Query("Description", &q, map[string]any{"id": graphql.ID(id)})
	return q.Node.PullRequest.Body, q.Node.PullRequest.ViewerCanUpdate, err
}

func (c *Client) Detail(id string) (*Detail, error) {
	var q detailQuery
	if err := c.gql.Query("Detail", &q, map[string]any{"id": graphql.ID(id)}); err != nil {
		return nil, err
	}
	return q.Node.PullRequest.toDomain(), nil
}

// Diff returns the unified diff of the pull request.
func (c *Client) Diff(repo string, number int) (string, error) {
	return read(c.diff, fmt.Sprintf("repos/%s/pulls/%d", repo, number))
}

// File is a file's contents at a commit.
func (c *Client) File(repo, sha, path string) (string, error) {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return read(c.raw, fmt.Sprintf("repos/%s/contents/%s?ref=%s", repo, strings.Join(parts, "/"), sha))
}

func read(c *api.RESTClient, path string) (string, error) {
	resp, err := c.Request("GET", path, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// ---- mutations ----

func (c *Client) Comment(prID, body string) error {
	return c.mutate(AddCommentInput{SubjectID: prID, Body: body})
}

func (c *Client) Reply(threadID, body string) error {
	return c.mutate(AddPullRequestReviewThreadReplyInput{ThreadID: threadID, Body: body})
}

// EditComment changes a top-level comment, EditThreadComment one in a review
// thread, and EditReview a review's summary.
func (c *Client) EditComment(id, body string) error {
	return c.mutate(UpdateIssueCommentInput{ID: id, Body: body})
}

func (c *Client) EditThreadComment(id, body string) error {
	return c.mutate(UpdatePullRequestReviewCommentInput{CommentID: id, Body: body})
}

func (c *Client) EditReview(id, body string) error {
	return c.mutate(UpdatePullRequestReviewInput{ReviewID: id, Body: body})
}

// Body is the text of a pull request, comment or review as it is now.
func (c *Client) Body(id string) (string, error) {
	var q bodyQuery
	if err := c.gql.Query("Body", &q, map[string]any{"id": graphql.ID(id)}); err != nil {
		return "", err
	}
	return q.Node.Comment.Body, nil
}

// EditTitle and EditDescription change the pull request itself.
func (c *Client) EditTitle(prID, title string) error {
	return c.mutate(UpdatePullRequestInput{PullRequestID: prID, Title: &title})
}

func (c *Client) EditDescription(prID, body string) error {
	return c.mutate(UpdatePullRequestInput{PullRequestID: prID, Body: &body})
}

func (c *Client) SetResolved(threadID string, resolved bool) error {
	if resolved {
		return c.mutate(ResolveReviewThreadInput{ThreadID: threadID})
	}
	return c.mutate(UnresolveReviewThreadInput{ThreadID: threadID})
}

// SetViewed is GitHub's per-file "Viewed" checkbox, so it syncs with the web.
func (c *Client) SetViewed(prID, path string, viewed bool) error {
	if viewed {
		return c.mutate(MarkFileAsViewedInput{PullRequestID: prID, Path: path})
	}
	return c.mutate(UnmarkFileAsViewedInput{PullRequestID: prID, Path: path})
}

func (c *Client) SubmitReview(prID string, event ReviewEvent, body string, drafts []DraftThread) error {
	in := AddPullRequestReviewInput{PullRequestID: prID, Event: event, Body: body}
	for _, d := range drafts {
		t := draftThreadInput{Path: d.Path, Line: d.Line, Side: d.Side, Body: d.Body}
		if d.StartLine > 0 && d.StartLine != d.Line {
			t.StartLine, t.StartSide = &d.StartLine, &d.Side
		}
		in.Threads = append(in.Threads, t)
	}
	c.reviewed.Store(prID, time.Now()) // before: lists load as soon as it's done
	err := c.mutate(in)
	if err != nil {
		c.reviewed.Delete(prID)
	}
	return err
}

// searchLag is how long GitHub's search may go on finding a pull request by
// what's no longer so. It's usually seconds.
const searchLag = 2 * time.Minute

// settleReviewed takes your review off what's asked of you on the pull
// requests you've only just reviewed, which search may not have noticed. If
// you've been asked again already, by name, it stays.
func (c *Client) settleReviewed(prs []PullRequest) {
	var wg sync.WaitGroup
	for i := range prs {
		pr := &prs[i]
		at, ok := c.reviewed.Load(pr.ID)
		if !ok || !pr.Roles.Has(RoleReviewer) || time.Since(at.(time.Time)) > searchLag {
			continue
		}
		wg.Go(func() {
			me, _ := c.Viewer()
			rs, _ := c.Reviewers(pr.ID)
			if !slices.ContainsFunc(rs, func(r Reviewer) bool { return !r.Team && r.Name == me && r.State == "" }) {
				pr.Roles = pr.Roles&^(RoleReviewer|RoleDirect) | RoleInvolved
			}
		})
	}
	wg.Wait()
}

// SetDraft converts the pull request to a draft, or marks it ready for review.
func (c *Client) SetDraft(prID string, draft bool) error {
	if draft {
		return c.mutate(ConvertPullRequestToDraftInput{PullRequestID: prID})
	}
	return c.mutate(MarkPullRequestReadyForReviewInput{PullRequestID: prID})
}

// React adds your reaction to a comment or review, or takes it away.
func (c *Client) React(subjectID string, r Reaction, on bool) error {
	if on {
		return c.mutate(AddReactionInput{SubjectID: subjectID, Content: r})
	}
	return c.mutate(RemoveReactionInput{SubjectID: subjectID, Content: r})
}

// mutate derives an entire GraphQL mutation from its input value:
//
//	AddCommentInput{…}  →  mutation AddComment($input: AddCommentInput!) {
//	                          addComment(input: $input) { clientMutationId } }
//
// The selection struct is synthesised at runtime with reflect.StructOf.
func (c *Client) mutate(input any) error {
	op := strings.TrimSuffix(reflect.TypeOf(input).Name(), "Input")
	field := strings.ToLower(op[:1]) + op[1:]
	shape := reflect.StructOf([]reflect.StructField{{
		Name: "Payload",
		Type: reflect.TypeFor[mutationResult](),
		Tag:  reflect.StructTag(fmt.Sprintf(`graphql:"%s(input: $input)"`, field)),
	}})
	err := c.gql.Mutate(op, reflect.New(shape).Interface(), map[string]any{"input": input})
	if err == nil {
		switch input.(type) {
		case AddReactionInput, RemoveReactionInput:
			c.marked.Add(1)
		case MarkFileAsViewedInput, UnmarkFileAsViewedInput: // only shown where it's done
		default:
			c.wrote.Add(1)
		}
	}
	return err
}

// Wrote is how many changes have been made on GitHub, and Marked how many
// of your reactions. When they go up, what's been loaded is out of date.
func (c *Client) Wrote() int64  { return c.wrote.Load() }
func (c *Client) Marked() int64 { return c.marked.Load() }

// OpenInBrowser opens url in the user's browser. Tests replace it.
var OpenInBrowser = func(url string) error { return browser.New("", io.Discard, io.Discard).Browse(url) }

// ---- schema → domain ----

func (p prCore) toDomain() PullRequest {
	pr := PullRequest{
		ID: p.ID, Number: p.Number, Title: p.Title, URL: p.URL,
		Repo: p.Repository.NameWithOwner, Author: p.Author.login(),
		HeadRef: p.HeadRefName, BaseRef: p.BaseRefName, HeadSHA: p.HeadRefOid,
		State: PRState(p.State), IsDraft: p.IsDraft,
		Decision: ReviewDecision(p.ReviewDecision), Mergeable: Mergeable(p.Mergeable),
		Additions: p.Additions, Deletions: p.Deletions, Files: p.ChangedFiles,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	if n := p.Commits.Nodes; len(n) > 0 && n[0].Commit.StatusCheckRollup != nil {
		pr.Checks = CheckState(n[0].Commit.StatusCheckRollup.State)
	}
	return pr
}

func (p prSummary) toDomain() PullRequest {
	pr := p.prCore.toDomain()
	pr.Comments = p.Comments.TotalCount
	pr.ThreadCount = len(p.ReviewThreads.Nodes)
	for _, t := range p.ReviewThreads.Nodes {
		if !t.IsResolved {
			pr.Unresolved++
		}
	}
	return pr
}

func (c commentNode) toDomain() Comment {
	return Comment{Ownership: c.ownership.toDomain(), ID: c.ID, Author: c.Author.login(), IsBot: c.Author.bot(), Body: c.Body, URL: c.URL, CreatedAt: c.CreatedAt, Mine: c.ReactionGroups.mine()}
}

// threadOf maps either thread shape (full or feed) onto the domain.
func threadOf(id, path, side string, line, start *int, resolved, outdated bool, comments []reviewCommentNode) Thread {
	t := Thread{
		ID: id, Path: path, Line: deref(line), StartLine: deref(start),
		Side: cmp.Or(Side(side), SideRight), IsResolved: resolved, IsOutdated: outdated,
		Comments: mapSlice(comments, func(c reviewCommentNode) Comment { return c.toDomain() }),
	}
	if len(comments) > 0 {
		t.DiffHunk = comments[0].DiffHunk
		if comments[0].PullRequestReview != nil {
			t.ReviewID = comments[0].PullRequestReview.ID
		}
	}
	return t
}

func (p prDetail) toDomain() *Detail {
	d := &Detail{PullRequest: p.prCore.toDomain(), Body: p.Body, MergeState: p.MergeStateStatus, CanUpdate: p.ViewerCanUpdate}
	for _, m := range []struct {
		ok bool
		m  MergeMethod
	}{{p.MergeSettings.SquashMergeAllowed, MergeSquash}, {p.MergeSettings.MergeCommitAllowed, MergeCommit}, {p.MergeSettings.RebaseMergeAllowed, MergeRebase}} {
		if m.ok {
			d.MergeMethods = append(d.MergeMethods, m.m)
		}
	}
	d.IssueComments = mapSlice(p.Comments.Nodes, commentNode.toDomain)
	for _, r := range p.Reviews.Nodes {
		if r.State == string(ReviewPending) {
			continue
		}
		at := r.CreatedAt
		if r.SubmittedAt != nil {
			at = *r.SubmittedAt
		}
		d.Reviews = append(d.Reviews, Review{Ownership: r.ownership.toDomain(), ID: r.ID, URL: r.URL, Author: r.Author.login(), Body: r.Body, State: ReviewState(r.State), CreatedAt: at, Mine: r.ReactionGroups.mine()})
	}
	for _, t := range p.ReviewThreads.Nodes {
		d.Threads = append(d.Threads, threadOf(t.ID, t.Path, t.DiffSide, t.Line, t.StartLine, t.IsResolved, t.IsOutdated, t.Comments.Nodes))
		if !t.IsResolved {
			d.Unresolved++
		}
	}
	d.ThreadCount, d.Comments = len(d.Threads), len(d.IssueComments)
	d.Viewed = map[string]bool{}
	for _, f := range p.Files.Nodes {
		d.Viewed[f.Path] = f.ViewerViewedState == "VIEWED"
	}
	return d
}

func mapSlice[A, B any](in []A, f func(A) B) []B {
	out := make([]B, len(in))
	for i, a := range in {
		out[i] = f(a)
	}
	return out
}

func deref[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return
}
