package github

import "time"

// The GraphQL documents are derived from these structs by reflection
// (shurcooL-graphql): field names become selections, `graphql` tags carry
// arguments and fragments. Change the shape here and the query follows.

type actor struct {
	Login    string
	Typename string `graphql:"__typename"` // "Bot" for apps like review bots and CI
}

func (a *actor) bot() bool { return a != nil && a.Typename == "Bot" }

func (a *actor) login() string {
	if a == nil {
		return "ghost"
	}
	return a.Login
}

type prCore struct {
	ID                string
	Number            int
	Title             string
	URL               string `graphql:"url"`
	State             string
	IsDraft           bool
	ReviewDecision    string
	Mergeable         string
	Additions         int
	Deletions         int
	ChangedFiles      int
	CreatedAt         time.Time
	UpdatedAt         time.Time
	HeadRefName       string
	BaseRefName       string
	HeadRefOid        string
	IsCrossRepository bool                                    // from a fork
	BaseRef           *struct{ Target *struct{ Oid string } } // the base branch as it is now; nil once it's deleted
	Author            *actor
	Repository        struct{ NameWithOwner string }
	Commits           struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *struct{ State string }
			}
		}
	} `graphql:"commits(last: 1)"`
}

type prSummary struct {
	prCore
	Comments      struct{ TotalCount int }
	ReviewThreads struct {
		Nodes []struct{ IsResolved bool }
	} `graphql:"reviewThreads(first: 100)"`
}

// reactionGroups is a comment's reactions: for each kind, whether you
// left one.
type reactionGroups []struct {
	Content          Reaction
	ViewerHasReacted bool
}

func (g reactionGroups) mine() []Reaction {
	var out []Reaction
	for _, r := range g {
		if r.ViewerHasReacted {
			out = append(out, r.Content)
		}
	}
	return out
}

type commentNode struct {
	ID             string
	ReactionGroups reactionGroups
	Body           string
	URL            string `graphql:"url"`
	CreatedAt      time.Time
	Author         *actor
	ownership
}

// ownership is whether you wrote something, and whether you may edit it:
// your own, or anyone's where you maintain the repository.
type ownership struct{ ViewerDidAuthor, ViewerCanUpdate bool }

func (o ownership) toDomain() Ownership {
	return Ownership{Yours: o.ViewerDidAuthor, CanEdit: o.ViewerCanUpdate}
}

type reviewCommentNode struct {
	commentNode
	DiffHunk          string
	PullRequestReview *struct{ ID string } // the review this comment was submitted in
}

type reviewNode struct {
	ID             string
	ReactionGroups reactionGroups
	URL            string `graphql:"url"`
	State          string
	Body           string
	SubmittedAt    *time.Time
	CreatedAt      time.Time
	Author         *actor
	ownership
}

type threadNode struct {
	ID         string
	Path       string
	Line       *int
	StartLine  *int
	DiffSide   string
	IsResolved bool
	IsOutdated bool
	Comments   struct {
		Nodes []reviewCommentNode
	} `graphql:"comments(first: 100)"`
}

// feedThreadNode is a lighter thread for the inbox feed: only the most
// recent comments.
type feedThreadNode struct {
	ID         string
	Path       string
	Line       *int
	StartLine  *int
	DiffSide   string
	IsResolved bool
	IsOutdated bool
	Comments   struct {
		Nodes []reviewCommentNode
	} `graphql:"comments(last: 15)"`
}

// feedPR is a pull request with its recent discussion, for the inbox feed.
type feedPR struct {
	prCore
	Comments struct {
		Nodes []commentNode
	} `graphql:"comments(last: 20)"`
	Reviews struct {
		Nodes []reviewNode
	} `graphql:"reviews(last: 20)"`
	ReviewThreads struct {
		Nodes []feedThreadNode
	} `graphql:"reviewThreads(last: 40)"`
}

type feedQuery struct {
	Search struct {
		Nodes []struct {
			PullRequest feedPR `graphql:"... on PullRequest"`
		}
	} `graphql:"search(query: $query, type: ISSUE, first: 30)"`
}

type prDetail struct {
	prCore
	Body             string
	MergeStateStatus string
	ViewerCanUpdate  bool
	MergeSettings    struct {
		MergeCommitAllowed, SquashMergeAllowed, RebaseMergeAllowed bool
	} `graphql:"mergeSettings: repository"`
	Comments struct {
		Nodes []commentNode
	} `graphql:"comments(first: 100)"`
	Reviews struct {
		Nodes []reviewNode
	} `graphql:"reviews(last: 100)"`
	ReviewThreads struct {
		Nodes []threadNode
	} `graphql:"reviewThreads(first: 100)"`
	Files struct {
		Nodes []struct {
			Path              string
			ViewerViewedState string
		}
	} `graphql:"files(first: 100)"`
}

type searchQuery struct {
	Search struct {
		Nodes []struct {
			PullRequest prSummary `graphql:"... on PullRequest"`
		}
	} `graphql:"search(query: $query, type: ISSUE, first: 50)"`
}

// historyQuery uses GitHub's newer search, the one that knows OR.
// Closed pull requests can be big: more at once and GitHub runs out of time.
type historyQuery struct {
	Search struct {
		IssueCount int
		PageInfo   struct {
			HasNextPage bool
			EndCursor   string
		}
		Nodes []struct {
			PullRequest prSummary `graphql:"... on PullRequest"`
		}
	} `graphql:"search(query: $query, type: ISSUE_ADVANCED, first: 25, after: $after)"`
}

type findQuery struct {
	Repository struct {
		PullRequest prSummary `graphql:"pullRequest(number: $number)"`
	} `graphql:"repository(owner: $owner, name: $name)"`
}

type detailQuery struct {
	Node struct {
		PullRequest prDetail `graphql:"... on PullRequest"`
	} `graphql:"node(id: $id)"`
}

// bodyQuery is the text of anything that has one: a pull request, a
// comment, a review.
type bodyQuery struct {
	Node struct {
		Comment struct{ Body string } `graphql:"... on Comment"`
	} `graphql:"node(id: $id)"`
}

type viewerQuery struct {
	Viewer struct{ Login, Name string }
}

// ---- mutation inputs: the Go type name *is* the GraphQL input type name ----

type AddCommentInput struct {
	SubjectID string `json:"subjectId"`
	Body      string `json:"body"`
}

type AddPullRequestReviewThreadReplyInput struct {
	ThreadID string `json:"pullRequestReviewThreadId"`
	Body     string `json:"body"`
}

type UpdateIssueCommentInput struct {
	ID   string `json:"id"`
	Body string `json:"body"`
}

type UpdatePullRequestReviewCommentInput struct {
	CommentID string `json:"pullRequestReviewCommentId"`
	Body      string `json:"body"`
}

type UpdatePullRequestReviewInput struct {
	ReviewID string `json:"pullRequestReviewId"`
	Body     string `json:"body"`
}

// UpdatePullRequestInput changes what's set and leaves the rest.
type UpdatePullRequestInput struct {
	PullRequestID string  `json:"pullRequestId"`
	Title         *string `json:"title,omitempty"`
	Body          *string `json:"body,omitempty"`
}

type MarkFileAsViewedInput struct {
	PullRequestID string `json:"pullRequestId"`
	Path          string `json:"path"`
}

type UnmarkFileAsViewedInput MarkFileAsViewedInput

type MergePullRequestInput struct {
	PullRequestID  string      `json:"pullRequestId"`
	MergeMethod    MergeMethod `json:"mergeMethod"`
	CommitHeadline string      `json:"commitHeadline,omitempty"`
	CommitBody     string      `json:"commitBody,omitempty"`
}

type ConvertPullRequestToDraftInput struct {
	PullRequestID string `json:"pullRequestId"`
}

type MarkPullRequestReadyForReviewInput struct {
	PullRequestID string `json:"pullRequestId"`
}

type AddReactionInput struct {
	SubjectID string   `json:"subjectId"`
	Content   Reaction `json:"content"`
}

type RemoveReactionInput struct {
	SubjectID string   `json:"subjectId"`
	Content   Reaction `json:"content"`
}

type ResolveReviewThreadInput struct {
	ThreadID string `json:"threadId"`
}

type UnresolveReviewThreadInput struct {
	ThreadID string `json:"threadId"`
}

type draftThreadInput struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Side      Side   `json:"side"`
	StartLine *int   `json:"startLine,omitempty"`
	StartSide *Side  `json:"startSide,omitempty"`
	Body      string `json:"body"`
}

type AddPullRequestReviewInput struct {
	PullRequestID string             `json:"pullRequestId"`
	Event         ReviewEvent        `json:"event"`
	Body          string             `json:"body,omitempty"`
	Threads       []draftThreadInput `json:"threads,omitempty"`
}

type mutationResult struct{ ClientMutationID *string }
