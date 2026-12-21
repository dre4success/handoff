package status

import (
	"fmt"
	"slices"
	"strings"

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
			w := &Work{From: k.from, Commit: k.commit, Requests: s.standing(item, k.from, k.commit), Live: live[k],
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

// standing lists the requests from one requester on one item at one commit
// that approvalAt weighs: an ask that ended whole before the latest was
// posted is left out, and so is a request asked again at the same commit. One
// superseded at another commit stays, as approvalAt then finds the work went
// on, and approves none of it (the reviewer, #1000).
func (s *Status) standing(item, from, commit string) []*Request {
	asks := map[int64][]*Request{}
	var latest int64
	var all []*Request
	for _, r := range s.Requests {
		if r.Entry.Item == item && r.Entry.From == from && r.Entry.Commit == commit {
			a := askOf(r)
			asks[a] = append(asks[a], r)
			latest = max(latest, a)
			all = append(all, r)
		}
	}
	var out []*Request
	for _, r := range all {
		a := askOf(r)
		if a != latest && askEnded(asks[a], latest) {
			continue
		}
		if by, ok := s.requests[r.SupersededBy]; r.State == Superseded && ok && by.Entry.Commit == commit {
			continue
		}
		out = append(out, r)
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
	var denied, waits, stale []string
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
		who := ""
		switch r.State {
		case Open, Claimed:
			who = r.Entry.To
		case Answered:
			who = r.Entry.From
		case AwaitingOperator:
			if undecided = true; w.decide {
				who = "the operator"
			}
		case Superseded:
			stale = append(stale, fmt.Sprintf("#%d to %s was replaced by #%d at another commit", r.Entry.ID, r.Entry.To, r.SupersededBy))
		}
		if rd := r.Round; rd != nil && rd.Pending() && !slices.Contains(stale, rd.MissingText()) {
			stale = append(stale, rd.MissingText())
		}
		if who != "" && !slices.Contains(waits, who) {
			waits = append(waits, who)
		}
	}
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

// GoAheadBlocks says why a go-ahead can't approve an item as it stands, even
// once every reviewer asked approves: for an item with something in review or
// awaiting the operator, or with a round that is incomplete or broken. It is
// what cover and roundBlocks check, in words. A withdrawal on an item that is
// done blocks nothing any more, so it isn't named.
func (s *Status) GoAheadBlocks(item string) []string {
	live := s.liveOn(item)
	if len(live) == 0 && s.PendingRound(item, "") == nil {
		return nil
	}
	var out []string
	for _, r := range live {
		if r.Entry.Commit != live[0].Entry.Commit {
			out = append(out, "its live requests name different commits")
			break
		}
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
	for _, r := range s.withdrawnOn(item) {
		out = append(out, fmt.Sprintf("%s withdrew its request #%d to %s, who hasn't been asked again", r.Entry.From, r.Entry.ID, r.Entry.To))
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
