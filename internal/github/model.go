// Package github is the gateway to GitHub. It speaks to the API through the
// same credentials the `gh` CLI uses and hands the rest of the app plain domain
// types — nothing outside this package knows GraphQL exists.
package github

import (
	"strings"
	"time"
)

type (
	PRState        string
	CheckState     string
	ReviewDecision string
	ReviewState    string
	Mergeable      string
	Side           string
	ReviewEvent    string
)

const (
	StateOpen   PRState = "OPEN"
	StateClosed PRState = "CLOSED"
	StateMerged PRState = "MERGED"

	ChecksSuccess  CheckState = "SUCCESS"
	ChecksFailure  CheckState = "FAILURE"
	ChecksError    CheckState = "ERROR"
	ChecksPending  CheckState = "PENDING"
	ChecksExpected CheckState = "EXPECTED"
	ChecksNone     CheckState = ""

	DecisionApproved         ReviewDecision = "APPROVED"
	DecisionChangesRequested ReviewDecision = "CHANGES_REQUESTED"
	DecisionReviewRequired   ReviewDecision = "REVIEW_REQUIRED"
	DecisionNone             ReviewDecision = ""

	ReviewApproved         ReviewState = "APPROVED"
	ReviewChangesRequested ReviewState = "CHANGES_REQUESTED"
	ReviewCommented        ReviewState = "COMMENTED"
	ReviewDismissed        ReviewState = "DISMISSED"
	ReviewPending          ReviewState = "PENDING"

	MergeableYes      Mergeable = "MERGEABLE"
	MergeableConflict Mergeable = "CONFLICTING"
	MergeableUnknown  Mergeable = "UNKNOWN"

	SideLeft  Side = "LEFT"  // the old version of the file
	SideRight Side = "RIGHT" // the new version of the file

	EventComment        ReviewEvent = "COMMENT"
	EventApprove        ReviewEvent = "APPROVE"
	EventRequestChanges ReviewEvent = "REQUEST_CHANGES"
)

// Role is how the viewer relates to a pull request. A PR can hold several.
type Role uint8

const (
	RoleAuthor   Role = 1 << iota
	RoleReviewer      // asked to review, by name or through a team
	RoleInvolved
	RoleDirect // asked to review by name
)

func (r Role) Has(o Role) bool { return r&o != 0 }

type PullRequest struct {
	ID, Title, URL, Repo, Author string
	Number                       int
	HeadRef, BaseRef, HeadSHA    string
	BaseSHA                      string // the base branch's latest commit
	State                        PRState
	IsDraft                      bool
	Fork                         bool // its branch is in another repository
	Decision                     ReviewDecision
	Checks                       CheckState
	Mergeable                    Mergeable
	Additions, Deletions, Files  int
	Comments                     int
	ThreadCount, Unresolved      int
	CreatedAt, UpdatedAt         time.Time
	Roles                        Role
}

// RepoURL is the repository's page.
func (p PullRequest) RepoURL() string {
	u, _, _ := strings.Cut(p.URL, "/pull/")
	return u
}

// Reaction is one of GitHub's reactions, by its GraphQL name.
type Reaction string

const (
	ReactEyes     Reaction = "EYES"
	ReactThumbsUp Reaction = "THUMBS_UP"
)

// Reactions are the ones you left on something.
type Reactions []Reaction

func (r Reactions) Has(x Reaction) bool {
	for _, y := range r {
		if y == x {
			return true
		}
	}
	return false
}

// Ownership is whether you wrote something, and whether you may edit it:
// your own, or anyone's where you maintain the repository.
type Ownership struct{ Yours, CanEdit bool }

type Comment struct {
	Ownership
	ID, Author, Body, URL string
	Mine                  Reactions // your reactions on it
	IsBot                 bool
	CreatedAt             time.Time
}

type Review struct {
	Ownership
	ID, URL      string
	Author, Body string
	State        ReviewState
	CreatedAt    time.Time
	Mine         Reactions // your reactions on it
}

// Reviewer is someone who has reviewed a pull request, or has been asked to.
type Reviewer struct {
	Name  string      // a login, or a team's name
	Team  bool        // asked as a team, and nobody has yet
	State ReviewState // their verdict, else that they commented; empty while they're being waited for
	Stale bool        // there are commits since they approved
}

type Thread struct {
	ID                     string
	ReviewID               string // the review the thread was started in, if any
	Path                   string
	Line, StartLine        int // 0 when the thread no longer maps onto the diff
	Side                   Side
	IsResolved, IsOutdated bool
	DiffHunk               string
	Comments               []Comment
}

// Latest is your latest comment in the thread, if you may edit it, for
// editing from a thread as a whole.
func (t Thread) Latest() (Comment, bool) {
	for i := len(t.Comments) - 1; i >= 0; i-- {
		if c := t.Comments[i]; c.Yours {
			return c, c.CanEdit
		}
	}
	return Comment{}, false
}

// Was is the lines the thread is on as they are in the pull request, which
// a suggested change replaces: the end of its hunk. None if the thread no
// longer maps onto the diff, or is on lines that were deleted.
func (t Thread) Was() []string {
	if t.Line == 0 || t.Side == SideLeft {
		return nil
	}
	n := 1
	if t.StartLine > 0 {
		n = t.Line - t.StartLine + 1
	}
	var out []string
	for l := range strings.Lines(t.DiffHunk) {
		l = strings.TrimRight(l, "\r\n")
		if l == "" || l[0] == ' ' || l[0] == '+' {
			out = append(out, strings.TrimPrefix(strings.TrimPrefix(l, " "), "+"))
		}
	}
	return out[max(0, len(out)-n):]
}

func (t Thread) At() time.Time {
	if len(t.Comments) == 0 {
		return time.Time{}
	}
	return t.Comments[0].CreatedAt
}

// MergeMethod is how a pull request is merged; GitHub's names.
type MergeMethod string

const (
	MergeSquash MergeMethod = "SQUASH"
	MergeCommit MergeMethod = "MERGE"
	MergeRebase MergeMethod = "REBASE"
)

type Detail struct {
	PullRequest
	Body          string
	MergeState    string        // GitHub's mergeStateStatus: CLEAN, BLOCKED, BEHIND, DIRTY, UNSTABLE, DRAFT…
	MergeMethods  []MergeMethod // the ones the repository allows, in GitHub's order of preference
	Stack         Stack         // what it's stacked on, if GitHub has it in a stack
	CanUpdate     bool          // you may merge it, or change its draft state
	IssueComments []Comment
	Reviews       []Review
	Reviewers     []Reviewer // the ones to act on first
	Threads       []Thread
	Viewed        map[string]bool // file path → you marked it viewed
}

type InboxKind int

const (
	ActComment InboxKind = iota // a top-level PR comment
	ActReview                   // a review with a verdict or summary
	ActThread                   // a comment in a review thread
)

// Inbox is one comment-ish event on a pull request, for the feed.
type Inbox struct {
	Ownership
	PR                    PullRequest
	Kind                  InboxKind
	ID, Author, Body, URL string
	IsBot                 bool
	At                    time.Time
	Review                ReviewState // ActReview
	Thread                *Thread     // ActThread: the thread (recent comments)
	Mine                  Reactions   // your reactions on it
	Index                 int         // ActThread: position within Thread.Comments
}

// DraftThread is a line comment that is queued locally until the review is
// submitted (GitHub's "Start a review" flow).
type DraftThread struct {
	Path            string
	Line, StartLine int
	Side            Side
	Body            string
}
