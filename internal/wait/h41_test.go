package wait

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dre4success/handoff/internal/record"
)

// H41 (row 121): an APPROVE after another reviewer's CHANGES or QUESTION on
// the same commit, already delivered, goes at once. Its requester owes that
// reviewer a response, and waits for this verdict before giving it (row 117).
func TestH41AnApproveAfterAChangesOrQuestionGoesAtOnce(t *testing.T) {
	for _, verdict := range []string{"CHANGES", "QUESTION"} {
		t.Run(verdict, func(t *testing.T) {
			h := newHeld(t)
			r1, r2 := h.ask("reviewer", "c"), h.ask("reviewer-2", "c")
			h.says(r1, "reviewer", verdict, "c")
			if code, out := h.listen(2, nil); code != ExitDelivered || strings.Join(ids(out), " ") != "#3" {
				t.Fatalf("the %s: exit %d:\n%s", verdict, code, out)
			}
			h.says(r2, "reviewer-2", "APPROVE", "c")
			code, out := h.listen(40, nil)
			if got := strings.Join(ids(out), " "); code != ExitDelivered || got != "#4" || h.clock.ticks > 1 {
				t.Fatalf("the APPROVE: exit %d, %q, at tick %d", code, got, h.clock.ticks)
			}
		})
	}
}

// A reviewer still at it, the review claimed or not yet, still holds an
// APPROVE back, though a third reviewer's CHANGES is delivered and owed a
// response; its verdict then carries the held one.
func TestH41AnApproveIsStillHeldWhileAnotherReviewerIsAtIt(t *testing.T) {
	for name, claimed := range map[string]bool{"claimed": true, "not claimed": false} {
		t.Run(name, func(t *testing.T) {
			h := newHeld(t)
			r1, r2, r3 := h.ask("reviewer", "c"), h.ask("reviewer-2", "c"), h.ask("reviewer-3", "c")
			if claimed {
				h.add(record.Entry{Kind: "claim", Item: "W1", From: "reviewer-3", Re: r3})
			}
			changes := h.says(r1, "reviewer", "CHANGES", "c")
			if code, out := h.listen(2, nil); code != ExitDelivered || !strings.HasSuffix(strings.Join(ids(out), " "), fmt.Sprintf("#%d", changes)) {
				t.Fatalf("the CHANGES: exit %d:\n%s", code, out)
			}
			approve := h.says(r2, "reviewer-2", "APPROVE", "c")
			if code, out := h.listen(5, nil); code != ExitTimeout || out != "" {
				t.Fatalf("held while reviewer-3 is at it: exit %d:\n%s", code, out)
			}
			last := h.says(r3, "reviewer-3", "APPROVE", "c")
			if code, out := h.listen(2, nil); code != ExitDelivered || strings.Join(ids(out), " ") != fmt.Sprintf("#%d #%d", approve, last) {
				t.Fatalf("the last verdict: exit %d:\n%s", code, out)
			}
		})
	}
}
