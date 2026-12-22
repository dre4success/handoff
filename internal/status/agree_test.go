package status

import (
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dre4success/handoff/internal/record"
)

// randomHistory plays n moves on W1 that the CLI allows, each by a request's
// own requester, reviewer or the operator, and calls each after every one.
func randomHistory(rnd *rand.Rand, n int, each func(b *builder, s *Status) bool) *builder {
	b := &builder{}
	// Half start with the operator there, whose APPROVEs then stay pending,
	// and half stay at one commit: a pending request keeps old asks counting,
	// which is where the faults were (the reviewer, #1049, #1054).
	roles, commits := []string{"reviewer", "reviewer-2", "reviewer-3"}, []string{commitA, commitB}[:1+rnd.Intn(2)]
	if rnd.Intn(2) == 0 {
		b.away(Operator)
	}
	for range n {
		s := Compute(b.entries)
		live := s.liveOn("W1")
		pick := func(ok func(*Request) bool) *Request {
			var in []*Request
			for _, r := range live {
				if ok(r) {
					in = append(in, r)
				}
			}
			if len(in) == 0 {
				return nil
			}
			return in[rnd.Intn(len(in))]
		}
		liveID := func(to string) int64 {
			if r, ok := s.Live("W1", "implementer", to); ok {
				return r.Entry.ID
			}
			return 0
		}
		commit := commits[rnd.Intn(len(commits))]
		switch k := rnd.Intn(20); {
		case k < 7 && s.PendingRound("W1", "") != nil:
			// A round was cut short: until it is complete, all the CLI lets
			// its requester post is the rest of it (row 106).
			rd := s.PendingRound("W1", "")
			for _, to := range rd.Missing() {
				b.member2(rd.ID, to, rd.Commit, rd.Panel, rd.Replaces)
			}
		case k < 5: // one request
			to := roles[rnd.Intn(3)]
			b.to("W1", to, commit, liveID(to))
		case k < 7: // a round to two or all three, one in three of them cut short
			panel := roles[:2+rnd.Intn(2)]
			id := int64(len(b.entries) + 1)
			replaces := map[string]int64{}
			for _, to := range panel {
				if old := liveID(to); old != 0 {
					replaces[to] = old
				}
			}
			written := panel
			if rnd.Intn(3) == 0 {
				written = panel[:1+rnd.Intn(len(panel)-1)]
			}
			for _, to := range written {
				b.member2(id, to, commit, panel, replaces)
			}
		case k < 16:
			if r := pick(func(r *Request) bool { return r.State != AwaitingOperator }); r != nil {
				b.verdict("W1", r.Entry.To, r.Entry.ID, []string{"APPROVE", "APPROVE", "CHANGES"}[rnd.Intn(3)], r.Entry.Commit)
			}
		case k < 17:
			if r := pick((*Request).Withdrawable); r != nil {
				b.add(record.Entry{Kind: "withdraw", Item: "W1", From: "implementer", Re: r.Entry.ID})
			}
		case k < 19:
			if r := pick(func(r *Request) bool { return r.State == AwaitingOperator }); r != nil {
				b.decide(r.Entry.ID, []string{"approve", "deny"}[rnd.Intn(2)])
			}
		case rnd.Intn(3) == 0: // the operator holds approved work, or its requester records it merged
			if aps := s.Approvals(0); len(aps) > 0 {
				re := aps[rnd.Intn(len(aps))].Requests[0].Entry.ID
				if rnd.Intn(2) == 0 {
					b.decide(re, "deny")
				} else {
					b.add(record.Entry{Kind: "merged", Item: "W1", From: "implementer", Re: re, Commit: commitC})
				}
			}
		case s.Away == nil:
			b.away(Operator)
		default:
			b.add(record.Entry{Kind: "back", From: Operator, Re: s.Away.ID})
		}
		if len(b.entries) > 0 && !each(b, Compute(b.entries)) {
			return b
		}
	}
	return nil
}

// member2 adds a round's request as post writes it, with what the round
// replaces.
func (b *builder) member2(round int64, to, commit string, panel []string, replaces map[string]int64) {
	b.add(record.Entry{Kind: "round", Item: "W1", From: "implementer", To: to, Commit: commit, Round: round,
		Panel: panel, Replaces: replaces, Supersedes: replaces[to], Title: "W1"})
}

// search is where a random test starts and how many histories it plays, or as
// HANDOFF_TEST_SEED and HANDOFF_TEST_HISTORIES say, for a longer one by hand.
func search(seed int64, n int) (*rand.Rand, int) {
	if v, err := strconv.ParseInt(os.Getenv("HANDOFF_TEST_SEED"), 10, 64); err == nil {
		seed = v
	}
	if v, err := strconv.Atoi(os.Getenv("HANDOFF_TEST_HISTORIES")); err == nil {
		n = v
	}
	return rand.New(rand.NewSource(seed)), n
}

func history(b *builder) string {
	var out []string
	for _, e := range b.entries {
		l := fmt.Sprintf("#%d %s", e.ID, e.Kind)
		if e.To != "" {
			l += " " + e.From + "→" + e.To
		}
		if e.Commit != "" {
			l += " @" + e.Commit[:1]
		}
		l += " " + e.Verdict + e.Decision
		if e.Re != 0 {
			l += fmt.Sprintf(" on #%d", e.Re)
		}
		if e.Supersedes != 0 {
			l += fmt.Sprintf(" replaces #%d", e.Supersedes)
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// everyAskedApproved checks what an approval promises from the requests
// alone, apart from approvalAt: nothing on the work is still in review, and
// each reviewer asked about it, in any ask not over before the latest began,
// approved it when last asked. byHand allows a last request withdrawn, which
// the operator can approve the rest without, and the go-ahead can't.
func everyAskedApproved(s *Status, commit string, byHand bool) bool {
	asks := map[int64][]*Request{}
	last := map[string]*Request{}
	var latest int64
	for _, r := range s.Requests {
		if r.Entry.Commit == commit {
			if r.live() {
				return false
			}
			a := askOf(r)
			asks[a] = append(asks[a], r)
			latest = max(latest, a)
			last[r.Entry.To] = r
		}
	}
	for a, rs := range asks {
		if a != latest && askEnded(rs, latest) {
			continue
		}
		for _, r := range rs {
			l := last[r.Entry.To]
			if byHand && l.State == Withdrawn {
				continue
			}
			if l.State != Decided || l.Verdict == nil || l.Verdict.Verdict != "APPROVE" || l.Decision != nil && l.Decision.Decision == "deny" || l.Held != nil {
				return false
			}
		}
	}
	return true
}

// What the go-ahead approves, every reviewer asked approved (the reviewer,
// #1049), and the inbox lists to merge; and an APPROVE that
// completes a review it doesn't approve has its reason in handoff log (H46):
// over random histories, the rules never disagree.
func TestH46TheGoAheadAndTheInboxAgree(t *testing.T) {
	// Enough to find the faults on main and in H46's first three rounds.
	rnd, n := search(7, 5000)
	covers, kept := 0, 0
	for range n {
		why := ""
		if bad := randomHistory(rnd, 18, func(b *builder, s *Status) bool {
			last := b.entries[len(b.entries)-1]
			for _, r := range s.Requests {
				if r.GoAhead != nil && r.CoveredAt == last.ID {
					if covers++; s.approvalAt("W1", r.Entry.From, r.Entry.Commit) == nil {
						why = "approved under the go-ahead, and not to merge"
					}
					if !everyAskedApproved(s, r.Entry.Commit, false) {
						why = "approved under the go-ahead, though not by every reviewer asked"
					}
				}
			}
			for _, ap := range s.Approvals(0) {
				if !everyAskedApproved(s, ap.Commit, true) {
					why = "to merge, though not approved by every reviewer asked"
				}
			}
			if live := s.liveOn("W1"); s.Away != nil && (last.Verdict == "APPROVE" || last.Kind == "away") && len(live) > 0 && !s.stillReviewed("W1") {
				if kept++; len(s.GoAheadBlocks("W1")) == 0 {
					why = "every live request approved, not under the go-ahead, and no reason given"
				}
				split := slices.ContainsFunc(live, func(r *Request) bool { return r.Entry.Commit != live[0].Entry.Commit })
				for _, al := range s.Alerts(time.Now(), time.Hour) {
					if !split && strings.Contains(al.Text, "name different commits") {
						why = "the operator is told the wrong reason: " + al.Text
					}
				}
			}
			return why == ""
		}); bad != nil {
			t.Fatalf("%s:\n%s\n\n%s", why, history(bad), standing(bad))
		}
	}
	t.Logf("%d approved under the go-ahead, %d kept from it", covers, kept)
	if covers < 200 || kept < 200 {
		t.Fatalf("too few met: %d approved, %d kept off", covers, kept)
	}
}
