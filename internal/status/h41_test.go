package status

import (
	"testing"
	"time"

	"github.com/dre4success/handoff/internal/record"
)

// H41 (row 121): an APPROVE after another reviewer's CHANGES on the same
// commit is work waiting for its requester at once, since it waits for that
// verdict before it posts again (row 117). The go-ahead still counts the
// response owed, so the item isn't yet covered.
func TestH41AnApproveAfterAChangesIsNotHeld(t *testing.T) {
	b := &builder{}
	r1 := b.add(record.Entry{Kind: "request", Item: "W1", From: "implementer", To: "reviewer", Commit: "c", Title: "W1"})
	r2 := b.add(record.Entry{Kind: "request", Item: "W1", From: "implementer", To: "reviewer-2", Commit: "c", Title: "W1"})
	at := time.Date(2026, 12, 2, 6, 57, 0, 0, time.UTC)
	b.add(record.Entry{Kind: "reply", Item: "W1", From: "reviewer", To: "implementer", Re: r1, Verdict: "CHANGES", Commit: "c", TS: at.Add(-time.Minute).Format(time.RFC3339)})
	ok := b.add(record.Entry{Kind: "reply", Item: "W1", From: "reviewer-2", To: "implementer", Re: r2, Verdict: "APPROVE", Commit: "c", TS: at.Format(time.RFC3339)})
	s := Compute(b.entries)
	if until, held := s.PartialApprove(b.entries[ok-1]); held {
		t.Fatalf("held until %v behind a response owed", until)
	}
	if got := s.WaitsFor("implementer", 0, "", nil, at.Add(time.Second)); got != ok {
		t.Fatalf("waiting: %d, want #%d", got, ok)
	}
	if !s.stillReviewed("W1") {
		t.Fatal("the go-ahead would cover the item before the CHANGES is answered")
	}
}
