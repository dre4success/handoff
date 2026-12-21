package status

import (
	"strings"
	"testing"
	"time"

	"github.com/dre4success/handoff/internal/record"
)

// H44 (row 123): how an item stands, as handoff log says it.

// standing is each piece of work on W1, its requests, and what keeps a
// go-ahead off it, a line each.
func standing(b *builder) string {
	s := Compute(b.entries)
	var out []string
	for _, w := range s.WorkOn("W1") {
		out = append(out, w.Commit[:1]+" "+w.From+": "+w.Standing())
		for _, r := range w.Requests {
			out = append(out, r.Line())
		}
	}
	for _, why := range s.GoAheadBlocks("W1") {
		out = append(out, "blocked: "+why)
	}
	for _, q := range s.Questions("W1") {
		out = append(out, "asked: "+Summary(q))
	}
	return strings.Join(out, "\n")
}

func (b *builder) stands(t *testing.T, when string, want ...string) {
	t.Helper()
	if got := standing(b); got != strings.Join(want, "\n") {
		t.Fatalf("%s, W1 stands:\n%s\n\nwant:\n%s", when, got, strings.Join(want, "\n"))
	}
}

// member adds a round's request, as one post writes each.
func (b *builder) member(round int64, to, commit string, panel ...string) int64 {
	if round == 0 {
		round = int64(len(b.entries) + 1)
	}
	return b.add(record.Entry{Kind: "round", Item: "W1", From: "implementer", To: to, Commit: commit, Round: round, Panel: panel, Title: "W1"})
}

func TestH44ARequestsLife(t *testing.T) {
	a := commitA[:1]
	b := &builder{}
	b.note("implementer", "reviewer", 0)
	b.stands(t, "with a note alone", "")
	req := b.request("W1", commitA, 0)
	b.stands(t, "asked", a+" implementer: not approved; waits for reviewer", "#2 to reviewer: not picked up yet")
	b.claim(req)
	b.stands(t, "claimed", a+" implementer: not approved; waits for reviewer", "#2 to reviewer: in review")
	q := b.reply(req, "QUESTION", commitA)
	b.stands(t, "after a QUESTION", a+" implementer: not approved; waits for implementer", "#2 to reviewer: QUESTION (#4); implementer owes a response")
	b.note("implementer", "reviewer", q)
	b.stands(t, "after its answer", a+" implementer: not approved; waits for reviewer", "#2 to reviewer: QUESTION (#4), answered; in review again")
	b.reply(req, "APPROVE", commitA)
	b.stands(t, "after an APPROVE, which is no approval", a+" implementer: not approved; waits for the operator", "#2 to reviewer: APPROVE (#6)")
	b.decide(req, "approve")
	b.stands(t, "approved", a+" implementer: approved by the operator (#7)", "#2 to reviewer: APPROVE (#6), approved by the operator (#7)")
	b.decide(req, "deny") // a hold (row 108)
	b.stands(t, "held", a+" implementer: approved by the operator (#7), then held by the operator (#8): don't merge it", "#2 to reviewer: APPROVE (#6), approved by the operator (#7)")
	// Asked again at the same commit: the hold is history.
	b.request("W1", commitA, 0)
	b.stands(t, "asked again", a+" implementer: not approved; waits for reviewer", "#9 to reviewer: not picked up yet")
}

func TestH44Denied(t *testing.T) {
	b := &builder{}
	req := b.request("W1", commitA, 0)
	b.reply(req, "APPROVE", commitA)
	b.decide(req, "deny")
	b.stands(t, "denied", commitA[:1]+" implementer: not approved; denied by the operator (#3)", "#1 to reviewer: APPROVE (#2), denied by the operator (#3)")
}

func TestH44RecordedMerged(t *testing.T) {
	b := &builder{}
	req := b.request("W1", commitA, 0)
	b.reply(req, "APPROVE", commitA)
	b.decide(req, "approve")
	b.add(record.Entry{Kind: "merged", Item: "W1", From: "implementer", Re: req, Commit: commitB})
	b.stands(t, "merged by a squash", commitA[:1]+" implementer: approved by the operator (#3), and recorded as merged as "+commitB[:12]+" by implementer (#4)",
		"#1 to reviewer: APPROVE (#2), approved by the operator (#3)")
}

// A round superseded whole is history; two APPROVEs at different commits
// don't add up to an approval, and it says why no go-ahead approves them.
func TestH44RoundsAndCommits(t *testing.T) {
	b := &builder{}
	panel := []string{"reviewer", "reviewer-2"}
	one := b.member(0, "reviewer", commitA, panel...)
	b.stands(t, "a round cut short", commitA[:1]+" implementer: not approved; waits for reviewer", "#1 to reviewer, round #1: not picked up yet",
		"blocked: the round #1 to reviewer and reviewer-2 has no request to reviewer-2")
	two := b.member(one, "reviewer-2", commitA, panel...)
	b.away(Operator)
	b.verdict("W1", "reviewer", one, "APPROVE", commitA)
	b.verdict("W1", "reviewer-2", two, "CHANGES", commitA)
	b.stands(t, "one APPROVE, one CHANGES", commitA[:1]+" implementer: not approved; waits for implementer",
		"#1 to reviewer, round #1: APPROVE (#4)", "#2 to reviewer-2, round #1: CHANGES (#5); implementer owes a response")
	fix := b.to("W1", "reviewer-2", commitB, two)
	b.stands(t, "one APPROVE at A, B in review", commitA[:1]+" implementer: not approved; waits for the item's other requests", "#1 to reviewer, round #1: APPROVE (#4)",
		"#2 to reviewer-2, round #1: CHANGES (#5), then replaced by #6 at another commit",
		commitB[:1]+" implementer: not approved; waits for reviewer-2", "#6 to reviewer-2: not picked up yet",
		"blocked: its live requests name different commits")
	b.verdict("W1", "reviewer-2", fix, "APPROVE", commitB)
	b.stands(t, "APPROVEs at two commits", commitA[:1]+" implementer: not approved; waits for the operator", "#1 to reviewer, round #1: APPROVE (#4)",
		"#2 to reviewer-2, round #1: CHANGES (#5), then replaced by #6 at another commit",
		commitB[:1]+" implementer: not approved; waits for the operator", "#6 to reviewer-2: APPROVE (#7)",
		"blocked: its live requests name different commits")
	last := b.to("W1", "reviewer", commitB, one)
	b.verdict("W1", "reviewer", last, "APPROVE", commitB)
	b.stands(t, "both at one commit", commitB[:1]+" implementer: approved under the operator's go-ahead #3",
		"#6 to reviewer-2: APPROVE (#7)", "#8 to reviewer: APPROVE (#9)")
}

// A denial while the rest of the round is in review shrinks its panel, and
// blocks the go-ahead (roundBlocks; the reviewer, #988).
func TestH44AShrunkPanel(t *testing.T) {
	b := &builder{}
	one := b.member(0, "reviewer", commitA, "reviewer", "reviewer-2")
	b.member(one, "reviewer-2", commitA, "reviewer", "reviewer-2")
	b.verdict("W1", "reviewer", one, "APPROVE", commitA)
	b.decide(one, "deny")
	b.stands(t, "one denied, one in review", commitA[:1]+" implementer: not approved; waits for reviewer-2",
		"#1 to reviewer, round #1: APPROVE (#3), denied by the operator (#4)", "#2 to reviewer-2, round #1: not picked up yet",
		"blocked: the operator denied a request of the round #1, which leaves its panel smaller than it asked")
}

func TestH44ABrokenRound(t *testing.T) {
	b := &builder{}
	one := b.member(0, "reviewer", commitA, "reviewer", "reviewer-2")
	b.member(one, "reviewer-2", commitB, "reviewer", "reviewer-2") // another commit
	if got := standing(b); !strings.Contains(got, "\nblocked: the round #1's requests don't match each other, which posting again can't repair") {
		t.Fatalf("a broken round:\n%s", got)
	}
}

// A request withdrawn keeps the go-ahead off while the rest is in review.
// Once the item is done, it blocks nothing.
func TestH44Withdrawn(t *testing.T) {
	b := &builder{}
	one, two := b.to("W1", "reviewer", commitA, 0), b.to("W1", "reviewer-2", commitA, 0)
	b.verdict("W1", "reviewer-2", two, "CHANGES", commitA)
	b.withdraw("implementer", two)
	b.stands(t, "one withdrawn", commitA[:1]+" implementer: not approved; waits for reviewer", "#1 to reviewer: not picked up yet",
		"#2 to reviewer-2: CHANGES (#3), then withdrawn by implementer (#4)",
		"blocked: implementer withdrew its request #2 to reviewer-2, who hasn't been asked again")
	b.verdict("W1", "reviewer", one, "APPROVE", commitA)
	b.decide(one, "approve")
	b.stands(t, "the other approved", commitA[:1]+" implementer: approved by the operator (#6)",
		"#1 to reviewer: APPROVE (#5), approved by the operator (#6)", "#2 to reviewer-2: CHANGES (#3), then withdrawn by implementer (#4)")

	b = &builder{}
	b.withdraw("implementer", b.request("W1", commitA, 0))
	b.stands(t, "all withdrawn", commitA[:1]+" implementer: not approved; withdrawn by implementer", "#1 to reviewer: withdrawn by implementer (#2)")
}

// Where each role may ask, one requester's work under way doesn't hide what
// became of another's.
func TestH44TwoRequesters(t *testing.T) {
	b := &builder{}
	one := b.request("W1", commitA, 0)
	b.reply(one, "APPROVE", commitA)
	b.decide(one, "approve")
	b.add(record.Entry{Kind: "request", Item: "W1", From: "reviewer-2", To: "reviewer", Commit: commitB, Title: "W1"})
	b.stands(t, "two requesters", commitA[:1]+" implementer: approved by the operator (#3)", "#1 to reviewer: APPROVE (#2), approved by the operator (#3)",
		commitB[:1]+" reviewer-2: not approved; waits for reviewer", "#4 to reviewer: not picked up yet")
}

// A question to the operator waits for an answer, on an item with no request
// too (the reviewer, #982).
func TestH44AQuestionToTheOperator(t *testing.T) {
	b := &builder{}
	q := b.note("implementer", Operator, 0)
	b.stands(t, "asked", "asked: #1 note W1 implementer → operator: n")
	b.decide(q, "approve")
	b.stands(t, "answered", "")
}

// The operator is named only when a decision is needed now, as Alerts tells
// them: with no go-ahead, at each APPROVE; under one, only once no reviewer
// or requester can complete it (the reviewer, #1000).
func TestH44WhoItWaitsFor(t *testing.T) {
	for _, away := range []bool{false, true} {
		b := &builder{}
		if away {
			b.away(Operator)
		} else {
			b.note("implementer", "reviewer", 0) // the same ids
		}
		one, _ := b.round(commitA)
		b.verdict("W1", "reviewer", one, "APPROVE", commitA)
		want := "not approved; waits for the operator and reviewer-2"
		if away {
			want = "not approved; waits for reviewer-2"
		}
		s := Compute(b.entries)
		if got := s.WorkOn("W1")[0].Standing(); got != want {
			t.Errorf("one APPROVE of two, away %v: %q, want %q", away, got, want)
		}
		asks := 0
		for _, a := range s.Alerts(time.Now(), time.Hour) {
			if a.Kind == Decide {
				asks++
			}
		}
		if (asks > 0) != strings.Contains(want, "the operator") {
			t.Errorf("away %v: %d alerts ask the operator to decide, and log says %q", away, asks, want)
		}
	}
}

// The reviewer's sequence in #1000: a round at A, one of it asked again at B
// and then back at A. The go-ahead records the APPROVEs, and approvalAt clears
// nothing, since the round's request was replaced at another commit. log
// says both, and lists nothing as approved.
func TestH44ApprovedAndNotClearedToMerge(t *testing.T) {
	b := &builder{}
	b.away(Operator)
	one, two := b.round(commitA)
	b.verdict("W1", "reviewer", one, "APPROVE", commitA)
	b.verdict("W1", "reviewer-2", two, "CHANGES", commitA)
	atB := b.to("W1", "reviewer-2", commitB, two)
	b.verdict("W1", "reviewer-2", atB, "CHANGES", commitB)
	back := b.to("W1", "reviewer-2", commitA, atB)
	b.verdict("W1", "reviewer-2", back, "APPROVE", commitA)
	if aps := Compute(b.entries).Approvals(0); len(aps) != 0 {
		t.Fatalf("to merge: %+v", aps[0])
	}
	b.stands(t, "back at A", commitA[:1]+" implementer: not cleared to merge: approved under the operator's go-ahead #1, but #3 to reviewer-2 was replaced by #6 at another commit",
		"#2 to reviewer, round #2: APPROVE (#4)", "#3 to reviewer-2, round #2: CHANGES (#5), then replaced by #6 at another commit", "#8 to reviewer-2: APPROVE (#9)")
}

// Work approved at A isn't hidden by a request at B, in review or withdrawn.
func TestH44OlderApprovedWorkShows(t *testing.T) {
	b := &builder{}
	req := b.request("W1", commitA, 0)
	b.reply(req, "APPROVE", commitA)
	b.decide(req, "approve")
	next := b.request("W1", commitB, 0)
	for _, when := range []string{"in review", "withdrawn"} {
		ws := Compute(b.entries).WorkOn("W1")
		if len(ws) != 2 || !ws[0].Older || ws[0].Commit != commitA || ws[0].Approval == nil || ws[1].Older || ws[1].Commit != commitB {
			t.Fatalf("B %s: %+v", when, ws)
		}
		b.withdraw("implementer", next)
	}
}
