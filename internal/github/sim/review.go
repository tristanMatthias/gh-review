package sim

import (
	"fmt"
	"slices"
)

// Review has someone review a pull request ("acme/api#412"), for showing
// what that looks like.
func (w *World) Review(ref, login, state string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, p := range w.PRs {
		if fmt.Sprintf("%s#%d", p.Repo, p.Number) == ref {
			p.Reviews = append(p.Reviews, Review{ID: w.id("PRR"), Author: User{Login: login}, State: state, At: w.Now})
			p.Asked = slices.DeleteFunc(p.Asked, func(u User) bool { return u.Login == login })
			verdicts := map[string]string{}
			for _, r := range p.Reviews {
				if r.State != "COMMENTED" {
					verdicts[r.Author.Login] = r.State
				}
			}
			p.Decision = "REVIEW_REQUIRED"
			for _, v := range verdicts {
				if p.Decision != "CHANGES_REQUESTED" {
					p.Decision = v
				}
			}
		}
	}
}
