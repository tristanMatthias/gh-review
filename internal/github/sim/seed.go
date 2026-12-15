package sim

import (
	"fmt"
	"strings"
	"time"
)

var (
	alex      = User{Login: "alex", Name: "Alex Rivera"}
	mira      = User{Login: "mira"}
	devon     = User{Login: "devon"}
	sam       = User{Login: "sam"}
	priya     = User{Login: "priya"}
	renovate  = User{Login: "renovate", Bot: true}
	actionsBo = User{Login: "github-actions", Bot: true}
	codecov   = User{Login: "codecov", Bot: true}
)

const (
	h = time.Hour
	m = time.Minute
	d = 24 * time.Hour
)

// New builds the demo world: the viewer "alex" works on acme's API, web app
// and infrastructure, with PRs in every state the UI distinguishes.
func New() *World { return NewAt(time.Now().Truncate(time.Minute)) }

// NewAt is New with the world's clock standing at now.
func NewAt(now time.Time) *World {
	w := &World{Viewer: alex, Now: now}
	w.seed()
	w.seedIssues()
	return w
}

// hunk builds one diff hunk, computing the @@ header from the lines
// (prefixed ' ', '+' or '-').
func hunk(oldStart, newStart int, ctx string, lines ...string) string {
	var o, n int
	for _, l := range lines {
		switch l[0] {
		case ' ':
			o, n = o+1, n+1
		case '-':
			o++
		case '+':
			n++
		}
	}
	head := fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, o, newStart, n)
	if ctx != "" {
		head += " " + ctx
	}
	return head + "\n" + strings.Join(lines, "\n") + "\n"
}

// newFile is a hunk adding a whole file.
func newFile(lines ...string) string {
	for i, l := range lines {
		lines[i] = "+" + l
	}
	return hunk(0, 1, "", lines...)
}

// line finds the new-file line number of the first line containing text.
func line(patch, text string) int {
	n := 0
	for l := range strings.Lines(patch) {
		switch {
		case strings.HasPrefix(l, "@@"):
			var o, oc, nc int
			_, _ = fmt.Sscanf(l, "@@ -%d,%d +%d,%d", &o, &oc, &n, &nc)
			n--
			continue
		case strings.HasPrefix(l, "-"):
			continue
		}
		n++
		if strings.Contains(l, text) {
			return n
		}
	}
	panic("sim: no line containing " + text)
}

type prSpec struct {
	repo, title, body   string
	number              int
	author              User
	head, base          string
	draft               bool
	decision, checks    string
	mergeable           string
	requested, involved bool
	team                bool          // requested through a team
	state               string        // OPEN if empty
	created, updated    time.Duration // ago
	files               []File
}

func (w *World) add(s prSpec) *PR {
	p := &PR{
		ID: w.id("PR"), Repo: s.repo, Title: s.title, Body: s.body, Number: s.number, Author: s.author,
		Head: s.head, Base: s.base, State: cmpOr(s.state, "OPEN"), Draft: s.draft, Decision: s.decision,
		Mergeable: cmpOr(s.mergeable, "MERGEABLE"), Checks: s.checks,
		ReviewRequested: s.requested, ByTeam: s.team, Involved: s.involved,
		Created: w.ago(s.created), Updated: w.ago(s.updated), Files: s.files,
	}
	w.PRs = append(w.PRs, p)
	w.ci(p)
	return p
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (w *World) comment(p *PR, by User, ago time.Duration, body string) {
	p.Comments = append(p.Comments, Comment{ID: w.id("IC"), Author: by, Body: body, At: w.ago(ago)})
}

func (w *World) reviewBy(p *PR, by User, state string, ago time.Duration, body string) string {
	r := Review{ID: w.id("PRR"), Author: by, State: state, Body: body, At: w.ago(ago)}
	p.Reviews = append(p.Reviews, r)
	return r.ID
}

// threadOn starts a review thread on the line of path containing text.
func (w *World) threadOn(p *PR, review, path, text string, comments ...Comment) *Thread {
	var f *File
	for i := range p.Files {
		if p.Files[i].Path == path {
			f = &p.Files[i]
		}
	}
	for i := range comments {
		comments[i].ID = w.id("RC")
	}
	p.Threads = append(p.Threads, Thread{ID: w.id("PRRT"), ReviewID: review, Path: path, Line: line(f.Patch, text),
		Side: "RIGHT", Hunk: upTo(f.Patch, text), Comments: comments})
	return &p.Threads[len(p.Threads)-1]
}

// upTo is the patch as GitHub quotes it on a thread: ending at its line.
func upTo(patch, text string) string {
	var out strings.Builder
	for l := range strings.Lines(patch) {
		out.WriteString(l)
		if !strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "@@") && strings.Contains(l, text) {
			break
		}
	}
	return strings.TrimRight(out.String(), "\n")
}

func (w *World) say(by User, ago time.Duration, body string) Comment {
	return Comment{Author: by, Body: body, At: w.ago(ago)}
}

func (w *World) seed() {
	// ---- yours: changes requested, with open threads ----
	rate := w.add(prSpec{repo: "acme/api", number: 412, author: alex, title: "Add rate limiting to public endpoints",
		head: "rate-limit", base: "main", decision: "CHANGES_REQUESTED", checks: "FAILURE",
		created: 3 * d, updated: 25 * m,
		// Windows line endings, as github.com's editor saves them
		body: strings.ReplaceAll("<!-- What does this change, and why? -->\n"+
			"Adds a token-bucket limiter in front of every `/v2` route.\n\n"+
			"- [x] 100 req/min per API key, burst of 20\n- [x] `429` responses carry `Retry-After`\n- [ ] limits per plan in the dashboard\n\n"+
			"```go\nr.Use(s.rateLimit) // before routing, so a flood never reaches a handler\n```\n\n"+
			"> [!NOTE]\n> Limits live in `config/plans.yaml`; **pro** gets ten times the free plan.\n\n"+
			"<details>\n<summary>Rollout</summary>\n\n1. Behind `rate_limit` for a day, logging only\n2. On for the free plan, then [everyone](https://example.com/rollout)\n\n- [ ] dashboards for `429`s\n\n</details>\n\n"+
			"Closes #398. Thanks @priya for the numbers in https://github.com/acme/api/pull/401.", "\n", "\r\n"),
		files: []File{
			{Path: "internal/ratelimit/limiter.go", New: true, Patch: newFile(
				"package ratelimit",
				"",
				"import (",
				"\t\"sync\"",
				"\t\"time\"",
				")",
				"",
				"// Limiter is a token bucket per API key.",
				"type Limiter struct {",
				"\tmu      sync.Mutex",
				"\tbuckets map[string]*bucket",
				"\trate    float64 // tokens per second",
				"\tburst   int",
				"}",
				"",
				"type bucket struct {",
				"\ttokens float64",
				"\tlast   time.Time",
				"}",
				"",
				"func New(perMinute, burst int) *Limiter {",
				"\treturn &Limiter{buckets: map[string]*bucket{}, rate: float64(perMinute) / 60, burst: burst}",
				"}",
				"",
				"// Allow reports whether key may make a request now.",
				"func (l *Limiter) Allow(key string) bool {",
				"\tl.mu.Lock()",
				"\tdefer l.mu.Unlock()",
				"\tb, ok := l.buckets[key]",
				"\tif !ok {",
				"\t\tb = &bucket{tokens: float64(l.burst), last: time.Now()}",
				"\t\tl.buckets[key] = b",
				"\t}",
				"\tnow := time.Now()",
				"\tb.tokens = min(float64(l.burst), b.tokens+now.Sub(b.last).Seconds()*l.rate)",
				"\tb.last = now",
				"\tif b.tokens < 1 {",
				"\t\treturn false",
				"\t}",
				"\tb.tokens--",
				"\treturn true",
				"}",
			)},
			{Path: "internal/server/routes.go", Around: routesGo, Patch: hunk(18, 18, "func (s *Server) routes() http.Handler {",
				" \tr := chi.NewRouter()",
				" \tr.Use(middleware.RequestID)",
				"-\tr.Use(middleware.Logger)",
				"+\tr.Use(middleware.RequestLogger(s.log))",
				" \tr.Use(middleware.Recoverer)",
				"+\tr.Use(s.rateLimit)",
				" ",
				" \tr.Route(\"/v2\", func(r chi.Router) {",
				" \t\tr.Get(\"/orders\", s.listOrders)",
				" \t\tr.Post(\"/orders\", s.createOrder)",
			) + hunk(61, 62, "",
				" }",
				" ",
				"+func (s *Server) rateLimit(next http.Handler) http.Handler {",
				"+\treturn http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {",
				"+\t\tif !s.limiter.Allow(r.Header.Get(\"X-Api-Key\")) {",
				"+\t\t\tw.Header().Set(\"Retry-After\", \"60\")",
				"+\t\t\thttp.Error(w, \"rate limit exceeded\", http.StatusTooManyRequests)",
				"+\t\t\treturn",
				"+\t\t}",
				"+\t\tnext.ServeHTTP(w, r)",
				"+\t})",
				"+}",
				"+",
				" func (s *Server) listOrders(w http.ResponseWriter, r *http.Request) {",
			)},
			{Path: "config/plans.yaml", Patch: hunk(1, 1, "",
				" plans:",
				"   free:",
				"     seats: 1",
				"+    requests_per_minute: 100",
				"   team:",
				"     seats: 10",
				"+    requests_per_minute: 1000",
			)},
		}})
	w.comment(rate, codecov, 3*d-10*m, "### Coverage report\n\n| File | Coverage | Δ |\n|---|---|---|\n| `internal/ratelimit/limiter.go` | 92.1% | **+92.1%** |\n| `internal/server/routes.go` | 78.4% | +1.2% |\n\nProject coverage: **81.3%** (+0.6%)")
	rv := w.reviewBy(rate, mira, "CHANGES_REQUESTED", 2*h, "Nice and small. Two things before this goes in: the empty-key case, and buckets are never evicted.")
	w.threadOn(rate, rv, "internal/server/routes.go", "s.limiter.Allow(",
		w.say(mira, 2*h, "Requests with no `X-Api-Key` all share the `\"\"` bucket, so one anonymous client can lock out every other one. Can we key on the client IP when the header is missing?"),
		w.say(alex, 90*m, "Good catch. I'll fall back to `r.RemoteAddr`, but behind the load balancer that's always the LB. I'll use `X-Forwarded-For` from the trusted proxy list."),
		w.say(mira, 25*m, "👍 that works. Please add a test for the missing-header path too."),
	)
	w.threadOn(rate, rv, "internal/ratelimit/limiter.go", "l.buckets[key] = b",
		w.say(mira, 2*h, "This map grows forever. With a few million keys it'll eat the pod's memory. Evict buckets that have been full for a while?\n\n```suggestion\n\t\tl.evictFull()\n\t\tl.buckets[key] = b\n```"),
	)
	w.threadOn(rate, rv, "config/plans.yaml", "requests_per_minute: 1000",
		w.say(priya, 5*h, "Should `enterprise` get its own limit here as well, or does it inherit `team`?"),
		w.say(alex, 4*h, "Inherits for now; sales wants it unlimited but that's a separate change."),
	).Resolved = true

	// ---- yours: a stack of four, in GitHub's stacks: the first is in ----
	table := w.add(prSpec{repo: "acme/api", number: 416, author: alex, title: "auth: add a refresh token table", state: "MERGED",
		head: "auth/token-table", base: "main", decision: "APPROVED", checks: "SUCCESS", created: 4 * d, updated: 1 * d,
		body: "Groundwork for the auth stack: a table for refresh tokens, with the family each one belongs to.",
		files: []File{{Path: "migrations/0042_refresh_tokens.sql", New: true, Patch: newFile(
			"CREATE TABLE refresh_tokens (",
			"  id         TEXT PRIMARY KEY,",
			"  user_id    TEXT NOT NULL REFERENCES users (id),",
			"  family     TEXT NOT NULL,",
			"  used       BOOLEAN NOT NULL DEFAULT FALSE,",
			"  expires_at TIMESTAMPTZ NOT NULL",
			");",
		)}}})
	store := w.add(prSpec{repo: "acme/api", number: 418, author: alex, title: "auth: extract token store",
		head: "auth/token-store", base: "main", decision: "APPROVED", checks: "SUCCESS", created: 2 * d, updated: 5 * h,
		body: "First of three: moves token persistence behind a `TokenStore` interface so the next PRs can change it safely. No behaviour change.",
		files: []File{{Path: "internal/auth/store.go", New: true, Patch: newFile(
			"package auth",
			"",
			"import \"context\"",
			"",
			"// TokenStore persists refresh tokens.",
			"type TokenStore interface {",
			"\tSave(ctx context.Context, t RefreshToken) error",
			"\tFind(ctx context.Context, id string) (RefreshToken, error)",
			"\tDelete(ctx context.Context, id string) error",
			"}",
		)}}})
	rate.Asked, rate.AskedTeams = []User{priya, devon}, []string{"platform"}
	w.reviewBy(store, devon, "APPROVED", 5*h, "")
	rotate := w.add(prSpec{repo: "acme/api", number: 419, author: alex, title: "auth: rotate refresh tokens on use",
		head: "auth/rotate", base: "auth/token-store", decision: "REVIEW_REQUIRED", checks: "FAILURE", created: 2 * d, updated: 3 * h,
		body: "Second of three: every refresh issues a new token and invalidates the old one. Reusing an old token revokes the whole family.",
		files: []File{{Path: "internal/auth/refresh.go", Patch: hunk(40, 40, "func (s *Service) Refresh(ctx context.Context, id string) (Pair, error) {",
			" \ttok, err := s.store.Find(ctx, id)",
			" \tif err != nil {",
			" \t\treturn Pair{}, err",
			" \t}",
			"-\treturn s.issue(ctx, tok.UserID)",
			"+\tif tok.Used {",
			"+\t\t// a replayed token: someone else has a copy",
			"+\t\treturn Pair{}, s.revokeFamily(ctx, tok.Family)",
			"+\t}",
			"+\tif err := s.store.MarkUsed(ctx, id); err != nil {",
			"+\t\treturn Pair{}, err",
			"+\t}",
			"+\treturn s.issueInFamily(ctx, tok.UserID, tok.Family)",
			" }",
		)}}})
	w.reviewBy(rotate, devon, "COMMENTED", 3*h, "Logic looks right. Holding approval until #418 merges.")
	revoke := w.add(prSpec{repo: "acme/api", number: 420, author: alex, title: "auth: revoke sessions on password change",
		head: "auth/revoke", base: "auth/rotate", draft: true, decision: "REVIEW_REQUIRED", checks: "PENDING", created: 1 * d, updated: 40 * m,
		body: "Third of three. WIP: still needs the email notification.",
		files: []File{{Path: "internal/auth/password.go", Patch: hunk(72, 72, "func (s *Service) ChangePassword(ctx context.Context, u User, pw string) error {",
			" \tif err := s.users.SetPassword(ctx, u.ID, hash); err != nil {",
			" \t\treturn err",
			" \t}",
			"+\tif err := s.revokeAll(ctx, u.ID); err != nil {",
			"+\t\treturn fmt.Errorf(\"revoke sessions: %w\", err)",
			"+\t}",
			" \treturn nil",
			" }",
		)}}})

	w.Stack(table, store, rotate, revoke)

	// ---- yours: approved, and failing ----
	dark := w.add(prSpec{repo: "acme/web", number: 233, author: alex, title: "Dark mode for the settings page",
		head: "settings-dark-mode", base: "main", decision: "APPROVED", checks: "SUCCESS", created: 4 * d, updated: 6 * h,
		body: "Uses the new colour tokens so the settings page follows the system theme.",
		files: []File{{Path: "src/settings/Settings.module.css", Patch: hunk(1, 1, "",
			" .page {",
			"-  background: #ffffff;",
			"-  color: #1f2328;",
			"+  background: var(--surface);",
			"+  color: var(--text);",
			" }",
		)}}})
	w.reviewBy(dark, sam, "APPROVED", 6*h, "Looks great in both themes. Ship it 🚢")
	dark.Reviews[0].Old, dark.Asked = true, []User{mira}
	pg := w.add(prSpec{repo: "acme/infra", number: 88, author: alex, title: "Bump Postgres to 17",
		head: "pg17", base: "main", decision: "REVIEW_REQUIRED", checks: "FAILURE", mergeable: "CONFLICTING", created: 6 * d, updated: 1 * d,
		files: []File{
			swap("modules/db/main.tf", dbMain, map[int]string{4: `  engine_version = "17.2"`, 16: `  name   = "acme-${var.env}-pg17"`, 17: `  family = "postgres17"`}),
			swap("modules/db/variables.tf", dbVars, map[int]string{7: `  default = "db.r7g.large"`}),
			swap("modules/db/README.md", dbReadme, map[int]string{7: "Postgres 17, upgraded in place: see the runbook."}),
			{Path: "docs/db-diagram.png", Binary: true, Patch: "pg17"},
		}})
	// …while main moved on under it: three of them conflict
	pg.Upstream = []File{
		swap("modules/db/main.tf", dbMain, map[int]string{4: `  engine_version = "16.6"`, 11: "  backup_retention_period = 14", 16: `  name   = "acme-${var.env}-v2"`}),
		swap("modules/db/variables.tf", dbVars, map[int]string{7: `  default = "db.r6g.xlarge"`}),
		swap("modules/db/README.md", dbReadme, map[int]string{3: "Terraform for acme's databases, one module per engine."}),
		{Path: "docs/db-diagram.png", Binary: true, Patch: "main"},
		swap("modules/cache/main.tf", []string{`resource "aws_elasticache_cluster" "main" {`, `  engine = "redis"`, `}`}, map[int]string{2: `  engine = "valkey"`}),
	}
	w.comment(pg, actionsBo, 1*d, "❌ **terraform plan** failed for `staging`:\n\n```\nError: Cannot upgrade postgres from 16.4 to 17.2: parameter group family mismatch\n```")

	// ---- asked to review ----
	pages := w.add(prSpec{repo: "acme/api", number: 415, author: devon, title: "Paginate /v2/orders with cursors",
		head: "orders-cursor", base: "main", decision: "REVIEW_REQUIRED", checks: "PENDING", requested: true, created: 20 * h, updated: 50 * m,
		body: "Offset pagination falls over past page 500. This switches `/v2/orders` to opaque cursors.\n\n**Breaking:** `?page=` is still accepted for one release, with a `Deprecation` header.",
		files: []File{
			{Path: "internal/server/orders.go", Patch: hunk(30, 30, "func (s *Server) listOrders(w http.ResponseWriter, r *http.Request) {",
				"-\tpage, _ := strconv.Atoi(r.URL.Query().Get(\"page\"))",
				"-\torders, err := s.db.Orders(r.Context(), page*50, 50)",
				"+\tcursor, err := decodeCursor(r.URL.Query().Get(\"cursor\"))",
				"+\tif err != nil {",
				"+\t\thttp.Error(w, \"bad cursor\", http.StatusBadRequest)",
				"+\t\treturn",
				"+\t}",
				"+\torders, next, err := s.db.OrdersAfter(r.Context(), cursor, 50)",
				" \tif err != nil {",
				" \t\ts.fail(w, err)",
				" \t\treturn",
				" \t}",
				"-\twriteJSON(w, orders)",
				"+\twriteJSON(w, page{Items: orders, Next: next.Encode()})",
				" }",
			)},
			{Path: "internal/server/cursor.go", New: true, Patch: newFile(
				"package server",
				"",
				"import (",
				"\t\"encoding/base64\"",
				"\t\"encoding/json\"",
				")",
				"",
				"type cursor struct {",
				"\tCreatedAt int64  `json:\"t\"`",
				"\tID        string `json:\"i\"`",
				"}",
				"",
				"func decodeCursor(s string) (cursor, error) {",
				"\tvar c cursor",
				"\tif s == \"\" {",
				"\t\treturn c, nil",
				"\t}",
				"\tb, err := base64.RawURLEncoding.DecodeString(s)",
				"\tif err != nil {",
				"\t\treturn c, err",
				"\t}",
				"\treturn c, json.Unmarshal(b, &c)",
				"}",
			)},
			{Path: "internal/db/orders.sql", Patch: hunk(1, 1, "",
				"-SELECT * FROM orders ORDER BY created_at DESC LIMIT $1 OFFSET $2;",
				"+SELECT * FROM orders",
				"+WHERE (created_at, id) < ($1, $2)",
				"+ORDER BY created_at DESC, id DESC",
				"+LIMIT $3;",
			)},
		}})
	w.comment(pages, priya, 45*m, "Mobile still sends `?page=`; thanks for keeping it for a release. @alex can you check the SQL? You wrote the original query.")

	forms := w.add(prSpec{repo: "acme/web", number: 240, author: sam, title: "Migrate checkout forms to react-hook-form",
		head: "rhf-checkout", base: "main", decision: "REVIEW_REQUIRED", checks: "SUCCESS", requested: true, created: 1 * d, updated: 15 * m,
		body: "Removes ~400 lines of hand-rolled validation. No visual changes.",
		files: []File{{Path: "src/checkout/AddressForm.tsx", Patch: hunk(1, 1, "",
			"-import { useState } from 'react';",
			"+import { useForm } from 'react-hook-form';",
			" ",
			" export function AddressForm({ onSubmit }: Props) {",
			"-  const [street, setStreet] = useState('');",
			"-  const [errors, setErrors] = useState<Errors>({});",
			"+  const { register, handleSubmit, formState: { errors } } = useForm<Address>();",
			"   return (",
			"-    <form onSubmit={() => validate(street) && onSubmit({ street })}>",
			"-      <input value={street} onChange={(e) => setStreet(e.target.value)} />",
			"+    <form onSubmit={handleSubmit(onSubmit)}>",
			"+      <input {...register('street', { required: true })} />",
			"       {errors.street && <Error>Street is required</Error>}",
			"     </form>",
			"   );",
			" }",
		)}}})
	rv = w.reviewBy(forms, alex, "COMMENTED", 4*h, "")
	w.threadOn(forms, rv, "src/checkout/AddressForm.tsx", "register('street'",
		w.say(alex, 4*h, "Should this trim whitespace? `\"   \"` passes `required`."),
		w.say(sam, 15*m, "Good point, added `setValueAs: (v) => v.trim()`. Does that look right to you?"),
	)

	vite := w.add(prSpec{repo: "acme/web", number: 241, author: renovate, title: "chore(deps): update dependency vite to v7",
		head: "renovate/vite-7.x", base: "main", decision: "REVIEW_REQUIRED", checks: "SUCCESS", requested: true, team: true, created: 9 * h, updated: 9 * h,
		body: "This PR contains the following updates:\n\n| Package | Change |\n|---|---|\n| vite | `6.3.5` → `7.0.2` |",
		files: []File{{Path: "package.json", Patch: hunk(20, 20, "",
			`     "typescript": "5.8.3",`,
			`-    "vite": "6.3.5"`,
			`+    "vite": "7.0.2"`,
			`   }`,
		)}}})
	w.comment(vite, renovate, 9*h, "Merge confidence: **high**. Release notes: https://github.com/vitejs/vite/releases/tag/v7.0.2")

	// ---- involved ----
	logs := w.add(prSpec{repo: "acme/api", number: 401, author: mira, title: "Structured logging with slog",
		head: "slog", base: "main", decision: "APPROVED", checks: "SUCCESS", involved: true, created: 5 * d, updated: 2 * h,
		files: []File{{Path: "cmd/api/main.go", Patch: hunk(9, 9, "func main() {",
			"-\tlog.SetFlags(log.LstdFlags | log.Lshortfile)",
			"+\tslog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))",
			" \tcfg := config.Load()",
		)}}})
	w.comment(logs, mira, 2*h, "@alex this changes the log format your Grafana dashboards parse. Can you take a look before I merge?")
	w.reviewBy(logs, devon, "APPROVED", 3*h, "")

	ci := w.add(prSpec{repo: "acme/infra", number: 85, author: devon, title: "Move CI to arm64 runners",
		head: "ci-arm64", base: "main", decision: "REVIEW_REQUIRED", checks: "SUCCESS", involved: true, created: 3 * d, updated: 7 * h,
		files: []File{{Path: ".github/workflows/ci.yml", Patch: hunk(8, 8, "",
			" jobs:",
			"   test:",
			"-    runs-on: ubuntu-latest",
			"+    runs-on: ubuntu-24.04-arm",
		)}}})
	w.comment(ci, alex, 1*d, "Our Docker images are amd64-only. Does the integration suite still pass?")
	w.comment(ci, devon, 7*h, "It does now: I added multi-arch builds in #84.")

	// ---- done with: what "All" reaches back to ----
	for i, p := range []struct {
		repo          string
		number        int
		author        User
		state, title  string
		path, del, in string
	}{
		{"acme/api", 399, alex, "MERGED", "Return 404, not 500, for unknown orders", "internal/server/orders.go", "http.StatusInternalServerError", "http.StatusNotFound"},
		{"acme/web", 229, sam, "MERGED", "Remember the last used currency", "src/currency.ts", "let last = 'USD';", "let last = load('currency') ?? 'USD';"},
		{"acme/infra", 84, devon, "MERGED", "Build multi-arch images", "docker-bake.hcl", `platforms = ["linux/amd64"]`, `platforms = ["linux/amd64", "linux/arm64"]`},
		{"acme/web", 226, alex, "CLOSED", "Try Bun for the test suite", "package.json", `"test": "vitest"`, `"test": "bun test"`},
		{"acme/api", 391, mira, "MERGED", "Drop the v1 webhooks", "internal/webhooks/v1.go", "const enabled = true", "const enabled = false"},
		{"acme/api", 388, alex, "MERGED", "Cache plan lookups for a minute", "internal/plans/cache.go", "const ttl = 0", "const ttl = time.Minute"},
		{"acme/web", 219, priya, "MERGED", "Fix focus order in the date picker", "src/DatePicker.tsx", "tabIndex={1}", "tabIndex={0}"},
		{"acme/infra", 79, alex, "MERGED", "Alert on queue depth, not age", "alerts/queue.yml", "metric: age", "metric: depth"},
		{"acme/api", 377, devon, "CLOSED", "Move orders to their own service", "cmd/orders/main.go", "package orders", "package main"},
		{"acme/web", 208, alex, "MERGED", "Lazy-load the charts bundle", "src/charts.ts", "import './charts';", "await import('./charts');"},
		{"acme/api", 365, alex, "MERGED", "Log slow queries with their plan", "internal/db/log.go", "const slow = time.Second", "const slow = 200 * time.Millisecond"},
		{"acme/infra", 71, mira, "MERGED", "Rotate the signing keys monthly", "modules/kms/main.tf", "rotation_days = 365", "rotation_days = 30"},
	} {
		ago := time.Duration(9+6*i) * d
		decision := map[string]string{"MERGED": "APPROVED", "CLOSED": "REVIEW_REQUIRED"}[p.state]
		w.add(prSpec{repo: p.repo, number: p.number, author: p.author, title: p.title, state: p.state, head: fmt.Sprintf("pr-%d", p.number), base: "main",
			decision: decision, checks: "SUCCESS", involved: true, created: ago + 2*d, updated: ago,
			files: []File{{Path: p.path, Patch: hunk(1, 1, "", "-"+p.del, "+"+p.in)}}})
	}
}

// routesGo is the rest of acme/api's routes.go, around what #412 changes.
var routesGo = strings.Split(`package server

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Server struct {
	db  *db.DB
	log *slog.Logger
}

// routes is every route, behind the middleware they share.
func (s *Server) routes() http.Handler {
		r.Get("/orders/{id}", s.getOrder)
		r.Post("/orders/{id}/cancel", s.cancelOrder)

		r.Get("/customers", s.listCustomers)
		r.Post("/customers", s.createCustomer)
		r.Get("/customers/{id}", s.getCustomer)
		r.Delete("/customers/{id}", s.deleteCustomer)

		r.Route("/webhooks", func(r chi.Router) {
			r.Get("/", s.listWebhooks)
			r.Post("/", s.createWebhook)
			r.Get("/{id}", s.getWebhook)
			r.Delete("/{id}", s.deleteWebhook)
		})
	})

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return r
}

// fail logs err and answers with a 500 that says nothing about it.
func (s *Server) fail(w http.ResponseWriter, err error) {
	s.log.Error("request failed", "err", err)
	http.Error(w, "something went wrong", http.StatusInternalServerError)
}

// page reads the page asked for, the first if it's missing or no number.
func page(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || n < 1 {
		return 1
	}
	return n
	page := page(r)
	orders, err := s.db.Orders(r.Context(), page*50, 50)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, orders)
}`, "\n")

// The Postgres module as it was when pg17 branched off main.
var (
	dbMain = []string{
		`resource "aws_db_instance" "main" {`,
		`  identifier     = "acme-${var.env}"`,
		`  engine         = "postgres"`,
		`  engine_version = "16.4"`,
		`  instance_class = var.instance_class`,
		``,
		`  allocated_storage     = 100`,
		`  max_allocated_storage = 500`,
		``,
		`  parameter_group_name    = aws_db_parameter_group.main.name`,
		`  backup_retention_period = 7`,
		`  deletion_protection     = true`,
		`}`,
		``,
		`resource "aws_db_parameter_group" "main" {`,
		`  name   = "acme-${var.env}"`,
		`  family = "postgres16"`,
		``,
		`  parameter {`,
		`    name  = "log_min_duration_statement"`,
		`    value = "500"`,
		`  }`,
		`}`,
	}
	dbVars = []string{
		`variable "env" {`,
		`  type = string`,
		`}`,
		``,
		`variable "instance_class" {`,
		`  type    = string`,
		`  default = "db.r6g.large"`,
		`}`,
	}
	dbReadme = []string{
		"# db",
		"",
		"Terraform for acme's database.",
		"",
		"## Version",
		"",
		"Postgres 16.",
	}
)
