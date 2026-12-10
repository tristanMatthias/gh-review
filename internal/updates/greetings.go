package updates

import (
	"math/rand/v2"
	"strings"
	"time"
)

// Pick chooses a greeting from n; tests and screenshots fix it.
var Pick = rand.IntN

// greetings by the time of day they suit, from the hour they start. Each
// has %s for your first name.
var byHour = []struct {
	from  int
	lines []string
}{
	{0, []string{
		"Burning the midnight oil, %s? The PRs will still be here at a sensible hour.",
		"It's past midnight, %s. The bugs are asleep. Mostly.",
		"Hello, night owl %s. 🦉 Let's be gentle with the merge button.",
		"Midnight snack and a code review, %s? Bold choice.",
		"The servers are quiet, %s. Suspiciously quiet.",
	}},
	{4, []string{
		"Up before the birds, %s? Even CI is still yawning.",
		"Early bird gets the green checkmark, %s. 🐦",
		"Good very-early morning, %s. Coffee first, then conflicts.",
		"Shh, %s. The world's still loading.",
	}},
	{7, []string{
		"Good morning, %s! ☕ Let's see what happened while you slept.",
		"Morning, %s. Fresh day, fresh diffs.",
		"Rise and review, %s. ☀️",
		"Good morning, %s. Your pull requests missed you.",
		"Top of the morning, %s. Let's ship something lovely.",
		"Morning, %s! The code has been busy without you.",
	}},
	{12, []string{
		"Lunchtime, %s. 🥪 Review one, then eat. Or the other way round.",
		"Good afternoon, %s. The day's half merged.",
		"Midday check-in, %s. How are we doing?",
		"Hello, %s. A sandwich and a small diff sound nice right now.",
	}},
	{14, []string{
		"Good afternoon, %s. The post-lunch slump is no match for you.",
		"Afternoon, %s. Time for a tea and a tidy review queue. 🍵",
		"Hey %s, the afternoon's young and so are these PRs.",
		"Afternoon, %s. Let's turn some reds into greens.",
	}},
	{17, []string{
		"Golden hour, %s. 🌇 Wrap one up before you go?",
		"Evening's coming, %s. Let's leave things nicer than we found them.",
		"Nearly home time, %s. One more approve for the road?",
		"Hey %s, the sun's setting on today's diffs.",
	}},
	{19, []string{
		"Good evening, %s. 🌙 Just a quick look, right?",
		"Evening, %s. The PRs have gathered for their bedtime story.",
		"Hello, %s. Evening reviews hit different.",
		"Good evening, %s. Your code's in its pyjamas.",
	}},
	{22, []string{
		"It's late, %s. Nothing here that can't wait till morning. Probably.",
		"Late shift, %s? Be kind to future you.",
		"Good night-ish, %s. ✨ The stars are out and so is CI.",
		"Burning the candle, %s? Let's keep it short and sweet.",
	}},
}

// byDay are extras for particular days.
var byDay = map[time.Weekday][]string{
	time.Monday:    {"Happy Monday, %s. Let's ease in gently.", "A brand new week, %s. Fresh branches all round. 🌱"},
	time.Wednesday: {"Halfway there, %s. Happy hump day. 🐫"},
	time.Friday:    {"It's Friday, %s! Maybe not the day to merge that big one. 😅", "Friday, %s. Review now, deploy on Monday."},
	time.Saturday:  {"It's the weekend, %s. The PRs will understand if you leave.", "A Saturday review, %s? Dedication."},
	time.Sunday:    {"Sunday, %s. Just peeking, we won't tell anyone.", "Lazy Sunday, %s. Nothing urgent, promise. Mostly."},
}

// byCard are extras for what's on the cards.
var byCard = map[kind][]string{
	ciFailed:    {"Hi %s. CI's having a moment. Let's go see why. 🔍", "Something went red, %s. Nothing a good log can't explain.", "%s, a test is crying for attention. 😢"},
	approved:    {"Good news, %s: someone said yes! 🎉", "%s, you've got approvals. The merge button is calling.", "Look at you, %s, getting approved. ✅"},
	changes:     {"%s, a reviewer has thoughts. Some of them might even be right.", "Feedback has arrived, %s. Deep breath. 🧘"},
	reviewAsked: {"%s, your keen eye is in demand. 👀", "Someone needs you, %s. Well, your review.", "Hey %s, your teammates are waiting on your wisdom."},
	teamAsked:   {"Your team has been asked for a review, %s. Feeling generous?"},
	mentioned:   {"Your name came up, %s. All good things, surely.", "%s, someone @'d you. You're popular today."},
	comments:    {"The comments are flowing, %s. 💬", "There's chatter on your PRs, %s."},
}

// caughtUp are for when nothing needs you.
var caughtUp = []string{
	"All clear, %s. Go touch some grass. 🌿",
	"Nothing needs you, %s. Enjoy the quiet. ✨",
	"Inbox zero, %s? In this economy?",
	"You're all caught up, %s. Treat yourself.",
}

// greeting picks one for now and these cards.
func greeting(name string, now time.Time, cards []card) string {
	var pool []string
	h := now.Hour()
	for i := len(byHour) - 1; i >= 0; i-- {
		if h >= byHour[i].from {
			pool = append(pool, byHour[i].lines...)
			break
		}
	}
	pool = append(pool, byDay[now.Weekday()]...)
	seen := map[kind]bool{}
	for _, c := range cards {
		if !seen[c.kind] {
			seen[c.kind] = true
			pool = append(pool, byCard[c.kind]...)
		}
	}
	if len(cards) == 0 {
		pool = append(pool, caughtUp...)
	}
	return strings.ReplaceAll(pool[Pick(len(pool))], "%s", name)
}
