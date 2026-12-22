package status

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dre4success/handoff/internal/record"
)

// Work is one requester's work on an item at one commit, for handoff log to
// say how it stands (row 123). Requests are those approvalAt weighs there: not
// one of an ask that had ended whole before the latest ask at the commit, nor
// one asked again at the same commit, which are history. One replaced at
// another commit is among them, since it keeps the rest from being merged.
type Work struct {
	From, Commit string
	Requests     []*Request // in order
	Live         bool       // one of them is still in review, or awaits the operator
	// Approval is set once the whole of it is approved, by approvalAt's rule,
	// and nil otherwise, or once it was held or recorded merged.
	Approval *Approval
	// Held is the operator's hold on it, and Merged its requester's record
	// that it was merged as another commit.
	Held, Merged *record.Entry
	// Older says the requester's work went on from here, to another commit,
	// while this was approved: the caller shows it unless it is in main.
	Older bool
	// decide says an APPROVE here needs the operator now, as Alerts tells
	// them: not while a go-ahead may yet cover it.
	decide bool
}

// WorkOn says how an item stands: for each requester, its work at each
// commit with a live request, or with none live, its latest, ended however it
// ended; and besides those, marked Older, each it has approved. It is empty
// for an item with no request.
func (s *Status) WorkOn(item string) []*Work {
	type key struct{ from, commit string }
	live, latest := map[key]bool{}, map[string]key{}
	hasLive := map[string]bool{}
	var keys []key // each requester's commits, in order
	for _, r := range s.Requests {
		if r.Entry.Item != item {
			continue
		}
		k := key{r.Entry.From, r.Entry.Commit}
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
		latest[k.from] = k
		if r.live() {
			live[k], hasLive[k.from] = true, true
		}
	}
	var out []*Work
	for _, k := range keys {
		ap := s.approvalAt(item, k.from, k.commit)
		now := live[k] || !hasLive[k.from] && latest[k.from] == k
		if now || ap != nil {
			w := &Work{From: k.from, Commit: k.commit, Requests: s.weighed(item, k.from, k.commit), Live: live[k],
				Approval: ap, Older: !now, decide: s.Away == nil || !s.stillReviewed(item)}
			for _, r := range w.Requests {
				if r.Held != nil {
					w.Held = r.Held
				}
				if r.Merged != nil {
					w.Merged = r.Merged
				}
			}
			out = append(out, w)
		}
	}
	return out
}

// How is how approved work was approved: "by the operator (#7)", "under the
// operator's go-ahead #9", or both.
func (ap *Approval) How() string { return how(ap.Decisions, ap.GoAhead) }

func how(decisions []*record.Entry, goAhead *record.Entry) string {
	var out []string
	if len(decisions) > 0 {
		var ids []string
		for _, d := range decisions {
			ids = append(ids, fmt.Sprintf("#%d", d.ID))
		}
		out = append(out, fmt.Sprintf("by the operator (%s)", strings.Join(ids, ", ")))
	}
	if goAhead != nil {
		out = append(out, fmt.Sprintf("under the operator's go-ahead #%d", goAhead.ID))
	}
	return strings.Join(out, " and ")
}

// Line says how a request stands: its reviewer and what they last said, and
// what ended it. A verdict is what the reviewer said, never that the work is
// approved, which Standing says.
func (r *Request) Line() string {
	line := fmt.Sprintf("#%d to %s", r.Entry.ID, r.Entry.To)
	if r.Round != nil {
		line += fmt.Sprintf(", round #%d", r.Round.ID)
	}
	said := ""
	if r.Verdict != nil {
		said = fmt.Sprintf("%s (#%d)", r.Verdict.Verdict, r.Verdict.ID)
	}
	switch r.State {
	case Open:
		return line + ": not picked up yet"
	case Claimed:
		if said != "" {
			// A note answered its QUESTION or CHANGES.
			return fmt.Sprintf("%s: %s, answered; in review again", line, said)
		}
		return line + ": in review"
	case Answered:
		return fmt.Sprintf("%s: %s; %s owes a response", line, said, r.Entry.From)
	case Superseded:
		if said != "" {
			said += ", then "
		}
		return fmt.Sprintf("%s: %sreplaced by #%d at another commit", line, said, r.SupersededBy)
	case Withdrawn:
		if said != "" {
			said += ", then "
		}
		return fmt.Sprintf("%s: %swithdrawn by %s (#%d)", line, said, r.Entry.From, r.WithdrawnBy.ID)
	case Decided:
		if d := r.Decision; d != nil && d.Decision == "deny" {
			return fmt.Sprintf("%s: %s, denied by the operator (#%d)", line, said, d.ID)
		} else if d != nil {
			return fmt.Sprintf("%s: %s, approved by the operator (#%d)", line, said, d.ID)
		}
	}
	return line + ": " + said
}

// Standing says whether the work is approved, and if not, who it waits for.
// The operator is named only when a decision is needed now: under a go-ahead,
// the last reviewer's APPROVE may complete it without one. Work the record
// says was approved, by a decision or the go-ahead, but which approvalAt
// doesn't clear, as when a request that counts there was replaced at another
// commit, is said to be not cleared to merge, and why.
// Whether approved work is in main only git can say, and the caller adds it.
func (w *Work) Standing() string {
	var decisions []*record.Entry
	var goAhead *record.Entry
	var denied, stale []string
	undecided := false
	for _, r := range w.Requests {
		switch {
		case r.GoAhead != nil:
			goAhead = r.GoAhead
		case r.Decision != nil && r.Decision.Decision == "approve":
			decisions = append(decisions, r.Decision)
		case r.Decision != nil:
			denied = append(denied, fmt.Sprintf("#%d", r.Decision.ID))
		}
		switch r.State {
		case AwaitingOperator:
			undecided = true
		case Superseded:
			stale = append(stale, fmt.Sprintf("#%d to %s was replaced by #%d at another commit", r.Entry.ID, r.Entry.To, r.SupersededBy))
		}
		if rd := r.Round; rd != nil && rd.Pending() && !slices.Contains(stale, rd.MissingText()) {
			stale = append(stale, rd.MissingText())
		}
	}
	waits := w.waitsFor("the operator")
	switch {
	case w.Approval != nil:
		return "approved " + w.Approval.How()
	case len(waits) > 0:
		return "not approved; waits for " + and(waits)
	case undecided:
		return "not approved; waits for the item's other requests"
	case w.Held != nil:
		return fmt.Sprintf("approved %s, then held by the operator (#%d): don't merge it", how(decisions, goAhead), w.Held.ID)
	case w.Merged != nil:
		return fmt.Sprintf("approved %s, and recorded as merged as %.12s by %s (#%d)", how(decisions, goAhead), w.Merged.Commit, w.Merged.From, w.Merged.ID)
	case len(denied) > 0:
		return fmt.Sprintf("not approved; denied by the operator (%s)", strings.Join(denied, ", "))
	}
	if len(stale) > 0 {
		if by := how(decisions, goAhead); by != "" {
			return fmt.Sprintf("not cleared to merge: approved %s, but %s", by, strings.Join(stale, ", and "))
		}
		return "not approved; " + strings.Join(stale, ", and ")
	}
	return "not approved; withdrawn by " + w.From
}

// waitsFor lists who the work waits for: a reviewer still to answer, its
// requester who owes a response, and the operator, by the name given, when a
// decision is needed now.
func (w *Work) waitsFor(operator string) []string {
	var out []string
	for _, r := range w.Requests {
		who := ""
		switch {
		case r.State == Open || r.State == Claimed:
			who = r.Entry.To
		case r.State == Answered:
			who = r.Entry.From
		case r.State == AwaitingOperator && w.decide:
			who = operator
		}
		if who != "" && !slices.Contains(out, who) {
			out = append(out, who)
		}
	}
	return out
}

// NeedsDecision says whether what awaits the operator needs a decision now.
// Under a go-ahead an APPROVE doesn't while the rest of the item's review may
// yet complete it, as Alerts tells them; they can still decide it (H48).
func (s *Status) NeedsDecision(t *Target) bool {
	return t.Request == nil || s.Away == nil || !s.stillReviewed(t.Entry.Item)
}

// InReview says, a line for each piece of work under way, which verdicts
// stand on it, who it waits for and when the record last saw anything on it,
// for the operator. It leaves out work that waits for nobody but them, which
// is listed as needing a decision. A round cut short has a line of its own
// when no other names it, as once all that was written of it has ended: its
// requester still has to complete it, and can post nothing else on the item
// (the reviewer, #1072). A line never says anyone is working, which the record
// can't know (H48).
func (s *Status) InReview(now time.Time) []string {
	var out []string
	var items []string
	for _, r := range s.Requests {
		if r.live() && !slices.Contains(items, r.Entry.Item) {
			items = append(items, r.Entry.Item)
		}
	}
	for _, item := range items {
		var works []*Work
		for _, w := range s.WorkOn(item) {
			if w.Live {
				works = append(works, w)
			}
		}
		for _, w := range works {
			name := orDash(item)
			if slices.ContainsFunc(works, func(o *Work) bool { return o.Commit != w.Commit }) {
				name += fmt.Sprintf(" @ %.12s", w.Commit)
			}
			if slices.ContainsFunc(works, func(o *Work) bool { return o.From != w.From }) {
				name += ", from " + w.From
			}
			if line := s.underWay(w, now); line != "" {
				out = append(out, name+": "+line)
			}
		}
	}
	for _, rd := range s.Rounds {
		missing := rd.MissingText()
		if !rd.Pending() || slices.ContainsFunc(out, func(l string) bool { return strings.Contains(l, missing) }) {
			continue
		}
		var of []*Request
		for _, r := range s.Requests {
			if r.Entry.Round == rd.ID {
				of = append(of, r)
			}
		}
		if slices.ContainsFunc(of, func(r *Request) bool { return r.State == AwaitingOperator }) {
			continue // the operator is asked about that one, with what the round lacks
		}
		next := fmt.Sprintf("waits for %s to post the same again", rd.From)
		if rd.Broken() {
			next = "only you can sort it out"
		}
		out = append(out, fmt.Sprintf("%s: %s; %s%s", orDash(rd.Item), missing, next, lastActivity(of, now)))
	}
	return out
}

// lastActivity says when the record last saw anything on the requests, the
// operator's decisions among them, as " (last activity 5 min ago)". Request.Last
// leaves those out, since it times how long an agent has been quiet.
func lastActivity(rs []*Request, now time.Time) string {
	var last record.Entry
	for _, r := range rs {
		for _, e := range []*record.Entry{&r.Last, r.Decision, r.Held, r.Merged} {
			if e != nil && e.ID > last.ID {
				last = *e
			}
		}
	}
	t, err := time.Parse(time.RFC3339, last.TS)
	if err != nil || t.After(now) {
		return ""
	}
	return fmt.Sprintf(" (last activity %s ago)", age(now.Sub(t)))
}

// underWay is the work's line in InReview, or "" when all that is live on it
// needs the operator now.
func (s *Status) underWay(w *Work, now time.Time) string {
	var said, rounds []string
	others := false
	for _, r := range w.Requests {
		if rd := r.Round; rd != nil && rd.Pending() && !slices.Contains(rounds, rd.MissingText()) {
			rounds = append(rounds, rd.MissingText())
		}
		if !r.live() {
			continue
		}
		others = others || r.State != AwaitingOperator || !w.decide
		if r.State == Answered || r.State == AwaitingOperator {
			said = append(said, r.Verdict.Verdict+" from "+r.Entry.To)
		}
	}
	if !others {
		return ""
	}
	parts := rounds
	if len(said) > 0 {
		parts = append(parts, strings.Join(said, ", "))
	}
	waits := "waits for the item's other requests"
	if who := w.waitsFor("you"); len(who) > 0 {
		waits = "waits for " + and(who)
	}
	var on []*Request // everything asked there, history too
	for _, r := range s.Requests {
		if r.Entry.Item == w.Requests[0].Entry.Item && r.Entry.From == w.From && r.Entry.Commit == w.Commit {
			on = append(on, r)
		}
	}
	return strings.Join(append(parts, waits), "; ") + lastActivity(on, now)
}

// GoAheadBlocks says why a go-ahead can't approve an item as it stands, even
// once every reviewer asked approves: for an item with something in review or
// awaiting the operator, or with a round that is incomplete or broken. It is
// what cover, roundBlocks and approvalAt check, in words. A withdrawal on an item that is
// done blocks nothing any more, so it isn't named.
func (s *Status) GoAheadBlocks(item string) []string {
	live := s.liveOn(item)
	if len(live) == 0 && s.PendingRound(item, "") == nil {
		return nil
	}
	var out []string
	split := slices.ContainsFunc(live, func(r *Request) bool { return r.Entry.Commit != live[0].Entry.Commit })
	if split {
		out = append(out, "its live requests name different commits")
	}
	for _, rd := range s.Rounds {
		switch {
		case rd.Item != item:
		case rd.Pending():
			out = append(out, rd.MissingText())
		case rd.shrunk():
			out = append(out, fmt.Sprintf("the operator denied a request of the round #%d, which leaves its panel smaller than it asked", rd.ID))
		}
	}
	if !split {
		out = append(out, s.uncleared(item, "the operator")...)
	}
	for _, r := range s.withdrawnOn(item) {
		out = append(out, fmt.Sprintf("%s withdrew its request #%d to %s, who hasn't been asked again", r.Entry.From, r.Entry.ID, r.Entry.To))
	}
	return out
}

// uncleared says what, besides a round or a withdrawal, keeps approvalAt from
// clearing the live work on an item once all of it is approved: a request
// there that the operator denied, or one replaced at another commit whose
// reviewer hasn't been asked again at this one (H46). operator is how to name
// them. The item's live requests are at one commit.
func (s *Status) uncleared(item, operator string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range s.liveOn(item) {
		if seen[l.Entry.From] {
			continue
		}
		seen[l.Entry.From] = true
		for _, r := range s.weighed(item, l.Entry.From, l.Entry.Commit) {
			switch id := r.Entry.ID; {
			case r.State == Withdrawn && !slices.Contains(s.withdrawnOn(item), r):
				out = append(out, fmt.Sprintf("%s withdrew #%d to %s, who hasn't been asked again at this commit", r.Entry.From, id, r.Entry.To))
			case r.live() || r.State == Withdrawn || r.Round != nil && (r.Round.Pending() || r.Round.shrunk()):
				// It may yet be approved, or is named above or below.
			case r.State == Superseded:
				out = append(out, fmt.Sprintf("#%d to %s was replaced by #%d at another commit, and %s hasn't been asked again at this one", id, r.Entry.To, r.SupersededBy, r.Entry.To))
			case r.Held != nil:
				out = append(out, fmt.Sprintf("%s held #%d to %s (#%d)", operator, id, r.Entry.To, r.Held.ID))
			case r.Merged != nil:
				out = append(out, fmt.Sprintf("#%d to %s was recorded as merged (#%d)", id, r.Entry.To, r.Merged.ID))
			case !approved(r):
				out = append(out, fmt.Sprintf("%s denied #%d to %s (#%d)", operator, id, r.Entry.To, r.Decision.ID))
			}
		}
	}
	return out
}

// Questions lists the notes on an item that wait for the operator's answer.
func (s *Status) Questions(item string) []record.Entry {
	var out []record.Entry
	for _, o := range s.operator {
		if o.Entry.Item == item && o.Decision == nil {
			out = append(out, o.Entry)
		}
	}
	return out
}
