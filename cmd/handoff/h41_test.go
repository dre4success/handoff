package main

import (
	"strings"
	"testing"
)

// H41 (row 121), through a session's hook, in H40 round 1's order: one
// reviewer's CHANGES wakes the implementer, which then waits for every
// verdict before it posts again (row 117); the other reviewer's APPROVE,
// which it waits for, wakes it at once, not 30 minutes later.
func TestH41TheHookGivesAnApproveAfterAChangesAtOnce(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	imp := claude("s-imp", cli(t))
	r.as(t, imp, "role", "implementer")
	out := r.ok(t, "implementer", "post", "--item", "W1", "--to", "reviewer,reviewer-2", "--commit", r.commitA, "--title", "W1", "--body", r.body(t, "b"))
	var reqs []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		reqs = append(reqs, idOf(t, l))
	}
	changes := idOf(t, r.ok(t, "reviewer", "reply", reqs[0], "--verdict", "CHANGES", "--commit", r.commitA, "--body", r.body(t, "fix this")))
	if woke := r.run(t, "", hookIn("s-imp", "Stop"), imp, "hook", "listen", "--timeout", "5s"); woke.code != exitWake || !strings.Contains(woke.err, "#"+changes+" reply") {
		t.Fatalf("the CHANGES: exit %d\n%s", woke.code, woke.err)
	}
	approve := idOf(t, r.ok(t, "reviewer-2", "reply", reqs[1], "--verdict", "APPROVE", "--commit", r.commitA, "--body", r.body(t, "ok")))
	if woke := r.run(t, "", hookIn("s-imp", "Stop"), imp, "hook", "listen", "--timeout", "5s"); woke.code != exitWake || !strings.Contains(woke.err, "#"+approve+" reply") {
		t.Fatalf("the APPROVE after the CHANGES was held: exit %d\n%s", woke.code, woke.err)
	}
}
