package main

import (
	"strings"
	"testing"
)

// Mid-review, the operator's plain handoff says who is waited for, and whether
// they need to act; under a go-ahead they can still decide early by the id (H48).
func TestH48HomeShowsWhatIsInReview(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	if out := r.ok(t, ""); strings.Contains(out, "in review:") {
		t.Fatalf("with nothing in review:\n%s", out)
	}
	r.away(t, "Merge when the reviewers approve.")
	r.ok(t, "implementer", "post", "--item", "W1", "--to", "reviewer,reviewer-2", "--commit", r.commitA, "--title", "x", "--body", r.body(t, "b"))
	r.ok(t, "reviewer", "reply", "2", "--verdict", "APPROVE", "--commit", r.commitA, "--body", r.body(t, "ok"))
	out := r.ok(t, "")
	if !strings.Contains(out, "\nNothing needs your decision.\n\nin review:\n  W1: APPROVE from reviewer; waits for reviewer-2 (last activity ") {
		t.Fatalf("one approved, under a go-ahead:\n%s", out)
	}
	// A question to the operator on the item doesn't hide its review.
	r.ok(t, "implementer", "note", "--item", "W1", "--to", "operator", "--title", "Ship it?", "--body", r.body(t, "Yes or no."))
	out = r.ok(t, "")
	if !strings.Contains(out, "Ship it?") || !strings.Contains(out, "\nin review:\n  W1: APPROVE from reviewer; waits for reviewer-2 (") || strings.Contains(out, "Nothing needs your decision.") {
		t.Fatalf("with a question on W1:\n%s", out)
	}
	if out, err := r.atTerminal(t, "", []step{{"[y/N]", "y"}}, "decide", "2", "--deny"); err != nil {
		t.Fatalf("deciding #2 early: %v\n%s", err, out)
	}
}

// What is in review is shown as it stands after the decisions just made, not
// before them (the reviewer, #1072).
func TestH48HomeAfterDeciding(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.ok(t, "implementer", "post", "--item", "W1", "--to", "reviewer,reviewer-2", "--commit", r.commitA, "--title", "x", "--body", r.body(t, "b"))
	r.ok(t, "reviewer", "reply", "1", "--verdict", "APPROVE", "--commit", r.commitA, "--body", r.body(t, "ok"))
	out, err := r.atTerminal(t, "", []step{{"[a/d/s]", "d"}, {"Note", ""}})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, after, ok := strings.Cut(out, "decision")
	if !ok || !strings.Contains(after, "W1: waits for reviewer-2 (last activity ") || strings.Contains(after, "waits for you") || strings.Contains(after, "not asked about") {
		t.Fatalf("after denying #1:\n%s", out)
	}
}

// A round cut short, with all that was written of it withdrawn, still shows:
// it blocks the item until it is posted again (the reviewer, #1072).
func TestH48HomeShowsACutRound(t *testing.T) {
	t.Parallel()
	r := newPanelRepo(t)
	if cut := r.postRound(t, []string{"HANDOFF_TEST_FAULT=first-line"}, "W1", r.commitA); cut.code == 0 {
		t.Fatalf("the round wasn't cut:\n%s", cut.out)
	}
	r.ok(t, "implementer", "withdraw", "1")
	want := "\nin review:\n  W1: the round #1 to reviewer, reviewer-2 and reviewer-3 has no request to reviewer-2 or reviewer-3; waits for implementer to post the same again (last activity "
	if out := r.ok(t, ""); !strings.Contains(out, want) {
		t.Fatalf("handoff:\n%s", out)
	}
}

// What came while the operator was deciding is shown as it would have been
// asked about: a note, and the approval of a round cut short, with what the
// round lacks (the reviewer, #1078).
func TestH48WhatCameWhileDeciding(t *testing.T) {
	t.Parallel()
	r := newPanelRepo(t)
	r.approved(t, "W1")
	if cut := r.postRound(t, []string{"HANDOFF_TEST_FAULT=first-line"}, "W2", r.commitA); cut.code == 0 {
		t.Fatalf("the round wasn't cut:\n%s", cut.out)
	}
	p, pause := pauseAt(t, "decided")
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.reached(t)
		r.ok(t, "reviewer", "reply", "3", "--verdict", "APPROVE", "--commit", r.commitA, "--body", r.body(t, "ok"))
		r.ok(t, "implementer", "note", "--item", "W3", "--to", "operator", "--title", "Ship it?", "--body", r.body(t, "Yes or no."))
		p.release(t)
	}()
	out, err := r.atTerminalWith(t, []string{pause}, []step{{"[a/d/s]", "a"}, {"Note", ""}})
	<-done
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, after, ok := strings.Cut(strings.ReplaceAll(out, "\r", ""), "\nnot asked about yet; run handoff again to decide:\n")
	if !ok {
		t.Fatalf("nothing said to have come:\n%s", out)
	}
	for _, want := range []string{
		"\n#3 request W2 implementer → reviewer: ",
		"\n  but the round #3 to reviewer, reviewer-2 and reviewer-3 has no request to reviewer-2 or reviewer-3\n",
		"Ship it?", "\n  | Yes or no.\n",
	} {
		if strings.Count(after, want) != 1 {
			t.Errorf("after deciding, %q is there %d times:\n%s", want, strings.Count(after, want), out)
		}
	}
	if strings.Contains(after, "#1 request W1") {
		t.Errorf("W1, just decided, is said to have come:\n%s", out)
	}
}

// So is what was left when the operator ended the questions with Ctrl-D.
func TestH48WhatIsLeftWhenTheInputEnds(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.approved(t, "W1")
	r.approved(t, "W2")
	out, err := r.atTerminal(t, "", []step{{"[a/d/s]", "\x04"}})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, after, ok := strings.Cut(strings.ReplaceAll(out, "\r", ""), "\nnot asked about yet; run handoff again to decide:\n")
	if !ok || !strings.Contains(after, "\n#3 request W2 implementer → reviewer: ") || strings.Contains(after, "#1 request W1") {
		t.Fatalf("W2 wasn't asked about:\n%s", out)
	}
}
