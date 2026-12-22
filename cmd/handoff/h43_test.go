package main

import (
	"strconv"
	"strings"
	"testing"
)

// H43 (row 122): the brief names what the go-ahead it quotes approved, and
// counts the rest.

// away gives a go-ahead at the operator's terminal, and returns its id.
func (r *repo) away(t *testing.T, words string) string {
	t.Helper()
	if out, err := r.atTerminal(t, "", nil, "away", words); err != nil {
		t.Fatalf("away: %v\n%s", err, out)
	}
	es := r.snap(t).Entries
	return strconv.FormatInt(es[len(es)-1].ID, 10)
}

func TestH43TheBriefNamesWhatItsGoAheadApproved(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	first := r.away(t, "Carry on.")
	since, _, _ := strings.Cut(r.snap(t).Entries[0].TS, "T")
	// awayLine is the brief's line about the go-ahead, after what it quotes.
	awayLine := func(id string) string {
		t.Helper()
		b := r.ok(t, "implementer", "brief")
		_, rest, ok := strings.Cut(b, "handoff show "+id+"`.")
		if !ok {
			t.Fatalf("the brief doesn't quote go-ahead #%s:\n%s", id, b)
		}
		line, _, _ := strings.Cut(rest, "\n")
		return line
	}
	is := func(id, want string) {
		t.Helper()
		if got := awayLine(id); got != want {
			t.Fatalf("after go-ahead #%s the brief says %q, want %q", id, got, want)
		}
	}
	both := func(item, commit string) string {
		t.Helper()
		one, two := r.toBoth(t, item, commit)
		r.approve(t, nil, "reviewer", one, commit)
		r.approve(t, nil, "reviewer-2", two, commit)
		return item + " (#" + one + ", #" + two + ")"
	}

	is(first, "")
	w1 := both("W1", r.commitA)
	is(first, " Approved under it so far: "+w1+".")

	// A second go-ahead with no back between: W1 was the first's. Its two
	// requests are one item.
	second := r.away(t, "Carry on again.")
	is(second, " Nothing approved under it yet; 1 item since "+since+", under an earlier one.")
	w2 := both("W2", r.commitA)
	is(second, " Approved under it so far: "+w2+". 1 more since "+since+", under an earlier one.")

	third := r.away(t, "Still away.")
	is(third, " Nothing approved under it yet; 2 items since "+since+", under earlier ones.")
	// W1 approved again, at a new commit, is named and not counted as well.
	again := both("W1", r.commitB)
	is(third, " Approved under it so far: "+again+". 1 more since "+since+", under an earlier one.")

	// back reports the whole time away, and credits no one go-ahead with it.
	out, err := r.atTerminal(t, "", nil, "back")
	if err != nil || !strings.Contains(out, "\r\napproved while you were away:\r\n  W1 @ "+r.commitA[:12]) || strings.Count(out, "\r\n  W1 @ ") != 2 || !strings.Contains(out, "\r\n  W2 @ ") {
		t.Fatalf("back: %v\n%s", err, out)
	}
	// The next spell away starts afresh.
	is(r.away(t, "Off again."), "")
	if out, err := r.atTerminal(t, "", nil, "back"); err != nil || !strings.Contains(out, "nothing was approved while you were away\r\n") {
		t.Fatalf("back, with nothing approved: %v\n%s", err, out)
	}
}

func TestH43TheReviewersBriefSaysWhenToRemoveItsWorktree(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	line := "\n- Remove your temporary worktree once you're done with a review, as after your APPROVE. After a CHANGES or QUESTION it can stay for the next round.\n"
	if b := r.ok(t, "reviewer", "brief"); !strings.Contains(b, line) {
		t.Fatalf("the reviewer's brief lacks the worktree line:\n%s", b)
	}
	if b := r.ok(t, "implementer", "brief"); strings.Contains(b, "temporary worktree") {
		t.Fatalf("the implementer, who reviews nothing, is told about worktrees:\n%s", b)
	}
}
