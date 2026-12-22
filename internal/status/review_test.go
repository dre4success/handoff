package status

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dre4success/handoff/internal/record"
)

// inReview is what the operator sees of the record so far, an entry a
// minute, a minute after its last; and which requests need their decision.
func inReview(t *testing.T, b *builder, want string, decide ...int64) {
	t.Helper()
	start := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	es := make([]record.Entry, len(b.entries))
	for i, e := range b.entries {
		e.TS = start.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		es[i] = e
	}
	s := Compute(es)
	if got := strings.Join(s.InReview(start.Add(time.Duration(len(es))*time.Minute)), "\n"); got != want {
		t.Errorf("after #%d, in review:\n%s\nwant:\n%s", len(es), got, want)
	}
	var needs []int64
	for _, o := range s.Inbox(Operator).AwaitingOperator {
		if s.NeedsDecision(o) {
			needs = append(needs, o.Entry.ID)
		}
	}
	if len(needs) != len(decide) {
		t.Fatalf("after #%d, need a decision: %v, want %v", len(es), needs, decide)
	}
	for i := range needs {
		if needs[i] != decide[i] {
			t.Fatalf("after #%d, need a decision: %v, want %v", len(es), needs, decide)
		}
	}
}

// With no go-ahead: each APPROVE needs the operator at once, and what they
// alone are waited for isn't listed twice.
func TestH48InReview(t *testing.T) {
	b := &builder{}
	inReview(t, b, "")
	one, two := b.round(commitA)
	inReview(t, b, "W1: waits for reviewer and reviewer-2 (last activity 1 min ago)")
	b.claim(one)
	b.verdict("W1", "reviewer", one, "CHANGES", commitA)
	inReview(t, b, "W1: CHANGES from reviewer; waits for implementer and reviewer-2 (last activity 1 min ago)")
	b.verdict("W1", "reviewer-2", two, "APPROVE", commitA)
	inReview(t, b, "W1: CHANGES from reviewer, APPROVE from reviewer-2; waits for implementer and you (last activity 1 min ago)", two)
	three, four := b.to("W1", "reviewer", commitB, one), b.to("W1", "reviewer-2", commitB, two)
	b.note("implementer", Operator, 0) // a question on the item hides nothing
	inReview(t, b, "W1: waits for reviewer and reviewer-2 (last activity 2 min ago)", 8)
	b.decide(8, "approve")
	b.verdict("W1", "reviewer", three, "APPROVE", commitB)
	b.verdict("W1", "reviewer-2", four, "APPROVE", commitB)
	inReview(t, b, "", three, four)
	b.decide(three, "approve")
	b.decide(four, "approve")
	inReview(t, b, "")
}

// Under a go-ahead, an APPROVE that waits for the rest needs no decision, and
// once the go-ahead can't cover the item, it does.
func TestH48UnderAGoAhead(t *testing.T) {
	b := &builder{}
	b.away(Operator)
	one, two := b.round(commitA)
	b.verdict("W1", "reviewer", one, "APPROVE", commitA)
	inReview(t, b, "W1: APPROVE from reviewer; waits for reviewer-2 (last activity 1 min ago)")
	b.verdict("W1", "reviewer-2", two, "CHANGES", commitA)
	inReview(t, b, "W1: APPROVE from reviewer, CHANGES from reviewer-2; waits for implementer (last activity 1 min ago)")
	atB := b.to("W1", "reviewer-2", commitB, two)
	inReview(t, b, "W1 @ aaaaaaaaaaaa: APPROVE from reviewer; waits for the item's other requests (last activity 2 min ago)\n"+
		"W1 @ bbbbbbbbbbbb: waits for reviewer-2 (last activity 1 min ago)")
	b.verdict("W1", "reviewer-2", atB, "APPROVE", commitB)
	inReview(t, b, "", one, atB)
}

// Two requesters' work on one item is told apart.
func TestH48TwoRequesters(t *testing.T) {
	b := &builder{}
	b.request("W1", commitA, 0)
	b.add(record.Entry{Kind: "request", Item: "W1", From: "reviewer-2", To: "reviewer", Commit: commitA, Title: "W1"})
	inReview(t, b, "W1, from implementer: waits for reviewer (last activity 2 min ago)\nW1, from reviewer-2: waits for reviewer (last activity 1 min ago)")
}

// A round cut short says so.
func TestH48AnIncompleteRound(t *testing.T) {
	b := &builder{}
	b.member(0, "reviewer", commitA, "reviewer", "reviewer-2")
	s := Compute(b.entries)
	if got := s.InReview(time.Now()); len(got) != 1 || got[0] != "W1: "+s.Rounds[0].MissingText()+"; waits for reviewer" {
		t.Fatalf("%q", got)
	}
}

// It still does once all that was written of it is withdrawn, or decided by
// the operator, until it is complete; and once only (the reviewer, #1072).
func TestH48ACutRoundWithNothingLive(t *testing.T) {
	for _, withdraw := range []bool{true, false} {
		b := &builder{}
		one := b.member(0, "reviewer", commitA, "reviewer", "reviewer-2")
		lacks := "W1: the round #1 to reviewer and reviewer-2 has no request to reviewer-2; "
		inReview(t, b, lacks+"waits for reviewer (last activity 1 min ago)")
		if withdraw {
			b.add(record.Entry{Kind: "withdraw", Item: "W1", From: "implementer", Re: one})
		} else {
			b.verdict("W1", "reviewer", one, "APPROVE", commitA)
			inReview(t, b, "", one)
			b.decide(one, "approve")
		}
		inReview(t, b, lacks+"waits for implementer to post the same again (last activity 1 min ago)")
		b.member(one, "reviewer-2", commitA, "reviewer", "reviewer-2")
		inReview(t, b, "W1: waits for reviewer-2 (last activity 1 min ago)")
	}
}

// The operator's own decision on the work is activity on it, though it isn't
// an agent's, which the quiet alerts time (the reviewer, #1072).
func TestH48ADecisionIsActivity(t *testing.T) {
	now := time.Date(2026, 1, 4, 9, 0, 0, 0, time.UTC)
	b := &builder{}
	one, two := b.round(commitA)
	b.verdict("W1", "reviewer", one, "APPROVE", commitA)
	b.decide(one, "deny")
	for i := range b.entries {
		b.entries[i].TS = now.Add(-72 * time.Hour).Format(time.RFC3339)
	}
	b.entries[len(b.entries)-1].TS = now.Add(-5 * time.Minute).Format(time.RFC3339)
	s := Compute(b.entries)
	if got := s.InReview(now); len(got) != 1 || !strings.HasSuffix(got[0], "waits for reviewer-2 (last activity 5 min ago)") {
		t.Fatalf("in review: %q", got)
	}
	if !slices.ContainsFunc(s.Alerts(now, time.Hour), func(a Alert) bool { return a.Kind == Quiet && strings.Contains(a.Text, fmt.Sprintf("#%d", two)) }) {
		t.Fatalf("no quiet alert for #%d: %v", two, s.Alerts(now, time.Hour))
	}
}

// How long ago is said as a person would: past two days, in days.
func TestH48Age(t *testing.T) {
	for d, want := range map[time.Duration]string{40 * time.Second: "40 s", 90 * time.Minute: "90 min", 47 * time.Hour: "47 h", 48 * time.Hour: "2 days", 756 * time.Hour: "31 days"} {
		if got := age(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

// The overview and handoff log never disagree about who is waited for, and
// between them the overview and the decisions asked for leave nothing out:
// over random histories.
func TestH48AgreesWithLog(t *testing.T) {
	rnd := rand.New(rand.NewSource(48))
	lines, cut := 0, 0
	for range 1000 {
		why := ""
		if bad := randomHistory(rnd, 18, func(b *builder, s *Status) bool {
			shown := s.InReview(time.Now())
			asked := map[int64]bool{}
			for _, o := range s.Inbox(Operator).AwaitingOperator {
				if s.NeedsDecision(o) {
					asked[o.Entry.ID] = true
				}
			}
			for _, w := range s.WorkOn("W1") {
				if !w.Live {
					continue
				}
				home := s.underWay(w, time.Now())
				if home == "" {
					for _, r := range w.Requests {
						if r.live() && !asked[r.Entry.ID] {
							why = fmt.Sprintf("#%d is in neither list", r.Entry.ID)
						}
					}
					continue
				}
				lines++
				if !slices.ContainsFunc(shown, func(l string) bool { return strings.HasSuffix(l, home) }) {
					why = "in review lacks " + home
				}
				_, log, _ := strings.Cut(w.Standing(), "waits for ")
				if _, h, _ := strings.Cut(home, "waits for "); strings.ReplaceAll(log, "the operator", "you") != h {
					why = fmt.Sprintf("log says %q, handoff %q", w.Standing(), home)
				}
			}
			for _, rd := range s.Rounds {
				if !rd.Pending() {
					continue
				}
				n := 0
				for _, l := range shown {
					n += strings.Count(l, rd.MissingText())
				}
				for id := range asked {
					if r := s.requests[id]; r != nil && r.Round == rd && n == 0 {
						n = 1 // asked about, with what the round lacks
					}
				}
				if cut++; n != 1 {
					why = fmt.Sprintf("the round #%d is shown %d times", rd.ID, n)
				}
			}
			return why == ""
		}); bad != nil {
			t.Fatalf("%s:\n%s", why, history(bad))
		}
	}
	if lines < 1000 || cut < 100 {
		t.Fatalf("only %d lines and %d cut rounds met", lines, cut)
	}
}
