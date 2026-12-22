package main

import (
	"strings"
	"testing"
)

// The reviewer's run in #1061: a round to replace a CHANGES is cut short and
// what was written of it withdrawn. The CHANGES still stands, so log shows it
// and the inbox lists nothing to merge, though the operator approved the other
// reviewer's request.
func TestH46ACutRoundHidesNoChanges(t *testing.T) {
	t.Parallel()
	r := newPanelRepo(t)
	r.ok(t, "implementer", "post", "--item", "W1", "--to", "reviewer,reviewer-2", "--commit", r.commitA, "--title", "x", "--body", r.body(t, "b"))
	r.ok(t, "reviewer", "reply", "1", "--verdict", "CHANGES", "--commit", r.commitA, "--body", r.body(t, "no"))
	r.ok(t, "reviewer-2", "reply", "2", "--verdict", "APPROVE", "--commit", r.commitA, "--body", r.body(t, "ok"))
	if out, err := r.atTerminal(t, "", []step{{"[y/N]", "y"}}, "decide", "2", "--approve"); err != nil {
		t.Fatalf("decide #2: %v\n%s", err, out)
	}
	if cut := r.postRound(t, []string{"HANDOFF_TEST_FAULT=first-line"}, "W1", r.commitA, "--supersedes", "1"); cut.code == 0 {
		t.Fatalf("the round wasn't cut:\n%s", cut.out)
	}
	r.ok(t, "implementer", "withdraw", "6")
	if out := r.ok(t, "", "log", "W1"); !strings.Contains(out, "from implementer: not approved; waits for implementer\n") || !strings.Contains(out, "\n  #1 to reviewer, round #1: CHANGES (#3); implementer owes a response\n") {
		t.Fatalf("log:\n%s", out)
	}
	if list := r.toMerge(t); list != "" {
		t.Fatalf("listed to merge:\n%s", list)
	}
}
