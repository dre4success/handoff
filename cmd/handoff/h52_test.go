package main

import (
	"strings"
	"testing"
)

// A session with no role is told to take the one the operator gives it, for
// now or not, listed or not; what it is told works for a role that isn't
// there yet (H52, row 141).
func TestH52ASessionTakesAnyRoleTheOperatorGives(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	start := r.run(t, "", hookIn("s-new", "SessionStart"), claude("s-new", cli(t)), "hook", "brief").out
	for _, want := range []string{
		"When the operator gives you one, even for now or only to talk an idea over, run `",
		" role <role>` (the roles are implementer, reviewer, reviewer-2); it prints your brief.",
		"If the operator gives you one not listed, such as reviewer-3, run it with that name: it says how to add it.",
		"Until then, leave handoff alone.",
	} {
		if !strings.Contains(start, want) {
			t.Errorf("a session with no role isn't told %q:\n%s", want, start)
		}
	}
	s := claude("s-new", cli(t))
	if res := r.run(t, "", "", s, "role", "reviewer-3"); res.code != 2 || !strings.Contains(res.err, " roles add reviewer-3`, then `") {
		t.Fatalf("role reviewer-3: exit %d\n%s", res.code, res.err)
	}
	if res := r.run(t, "", "", s, "roles", "add", "reviewer-3"); res.code != 0 {
		t.Fatalf("roles add reviewer-3: exit %d\n%s", res.code, res.err)
	}
	if res := r.run(t, "", "", s, "role", "reviewer-3"); res.code != 0 || !strings.Contains(res.out, "You are now reviewer-3 in ") {
		t.Fatalf("role reviewer-3, once added: exit %d\n%s%s", res.code, res.out, res.err)
	}
}
