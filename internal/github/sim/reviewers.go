package sim

import "slices"

// reviewers is who was asked to review p, and the latest from each who has.
func (w *World) reviewers(p *PR) obj {
	asked := []obj{}
	user := func(u User) {
		asked = append(asked, obj{"requestedReviewer": obj{"__typename": "User", "login": u.Login}})
	}
	team := func(n string) { asked = append(asked, obj{"requestedReviewer": obj{"__typename": "Team", "name": n}}) }
	for _, u := range p.Asked {
		user(u)
	}
	if p.ReviewRequested && p.ByTeam {
		team("web")
	} else if p.ReviewRequested {
		user(w.Viewer)
	}
	for _, n := range p.AskedTeams {
		team(n)
	}

	latest := func(states ...string) obj {
		out, seen := []obj{}, map[string]bool{}
		for _, r := range slices.Backward(p.Reviews) {
			if seen[r.Author.Login] || !slices.Contains(states, r.State) {
				continue
			}
			seen[r.Author.Login] = true
			sha := p.sha()
			if r.Old {
				sha = p.older(1)
			}
			out = append(out, obj{"author": actor(r.Author), "state": r.State, "commit": obj{"oid": sha}})
		}
		return obj{"nodes": out}
	}
	return obj{"headRefOid": p.sha(), "author": actor(p.Author), "reviewRequests": obj{"nodes": asked},
		"verdicts": latest("APPROVED", "CHANGES_REQUESTED", "DISMISSED"),
		"latest":   latest("APPROVED", "CHANGES_REQUESTED", "DISMISSED", "COMMENTED")}
}
