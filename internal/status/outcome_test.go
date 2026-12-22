package status

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/dre4success/handoff/internal/record"
)

// What back says of the last approval on each piece of work agrees with what
// handoff log says of it now, over random histories (the reviewer, #1090).
func TestH49OutcomesAgreeWithLog(t *testing.T) {
	rnd, n := search(49, 4000)
	met := map[string]int{}
	for range n {
		why := ""
		if bad := randomHistory(rnd, 24, func(b *builder, s *Status) bool {
			if s.Away == nil {
				return true
			}
			outs := s.Outcomes(s.AwaySince.ID)
			listed := 0
			for _, o := range outs {
				listed += len(o.Requests)
				if o.Next {
					met["next"]++
					if got := o.Text("main", false, nil); !strings.HasSuffix(got, "approved again") {
						why = "with a next line, says " + got
					}
					continue
				}
				got := o.Text("main", false, nil)
				for _, w := range s.WorkOn("W1") {
					if w.Commit != o.Commit {
						continue
					}
					log, want := w.Standing(), ""
					switch {
					case w.Approval != nil:
						want = "not in main yet"
					case strings.Contains(log, ", then held by the operator"):
						want = fmt.Sprintf("held by you (#%d)", w.Held.ID)
					case strings.Contains(log, ", and recorded as merged"):
						want = fmt.Sprintf(" (#%d)", w.Merged.ID)
					}
					// Whatever git answers, back says so when it isn't approved
					// now, and only then (the reviewer, #1096).
					for _, l := range []string{got, o.Text("main", true, nil), o.Text("main", false, errors.New("no branch"))} {
						if strings.Contains(l, "asked about again, and not approved as it stands") != (want == "") {
							why = fmt.Sprintf("log says %q, back %q", log, l)
						}
					}
					if want == "" {
						met["not approved"]++
						if o.Held != nil && !o.Again {
							met["held, asked again"]++
						}
						continue
					}
					if o.Again {
						met["again"]++
					}
					if k := strings.Fields(want)[0]; k == "not" || k == "held" {
						met[k]++
					} else {
						met["merged"]++
					}
					if !strings.HasSuffix(got, want) {
						why = fmt.Sprintf("log says %q, back %q", log, got)
					}
				}
			}
			if n := len(s.ApprovedSince(s.AwaySince.ID)); listed != n {
				why = fmt.Sprintf("%d requests listed of %d", listed, n)
			}
			return why == ""
		}); bad != nil {
			t.Fatalf("%s:\n%s", why, history(bad))
		}
	}
	t.Logf("met %v", met)
	for _, k := range []string{"next", "again", "not", "held", "merged", "not approved", "held, asked again"} {
		if met[k] == 0 {
			t.Errorf("never met %q", k)
		}
	}
}

// Work held, then approved again by hand once the request still open there was
// withdrawn, isn't held: its commit in main is no surprise to the operator.
func TestH49AWithdrawalCanCompleteAnApproval(t *testing.T) {
	b := &builder{}
	b.away(Operator)
	one, two := b.round(commitA)
	b.verdict("W1", "reviewer", one, "APPROVE", commitA)
	b.verdict("W1", "reviewer-2", two, "APPROVE", commitA)
	b.decide(one, "deny")
	if n := len(Compute(b.entries).Holds(0)); n != 1 {
		t.Fatalf("%d holds, want 1", n)
	}
	three, four := b.round(commitA)
	b.verdict("W1", "reviewer", three, "APPROVE", commitA)
	b.decide(three, "approve")
	b.add(record.Entry{Kind: "withdraw", Item: "W1", From: "implementer", Re: four})
	s := Compute(b.entries)
	if len(s.Approvals(0)) != 1 || len(s.Holds(0)) != 0 {
		t.Fatalf("to merge %v, held %v", s.Approvals(0), s.Holds(0))
	}
}

// Each thing the record says, with each answer git gives.
func TestH49OutcomeText(t *testing.T) {
	held, merged := &record.Entry{ID: 6}, &record.Entry{ID: 8, From: "implementer", Commit: commitC}
	const m = "recorded by implementer as merged, as cccccccccccc (#8)"
	const asked = "asked about again, and not approved as it stands"
	const cant = "can't tell whether it is in main: no branch"
	for _, c := range []struct {
		o                Outcome
		not, in, unknown string
	}{
		{Outcome{}, "not in main yet", "in main", cant},
		{Outcome{Asked: true}, asked + "; not in main yet", asked + "; its commit is in main", asked + "; " + cant},
		{Outcome{Held: held, Asked: true}, "held by you (#6), then " + asked, "held by you (#6), then " + asked + "; its commit is in main", "held by you (#6), then " + asked + "; " + cant},
		{Outcome{Held: held, Again: true, Asked: true}, "held by you (#6), then approved again, then " + asked + "; not in main yet",
			"held by you (#6), then approved again, then " + asked + "; its commit is in main", "held by you (#6), then approved again, then " + asked + "; " + cant},
		{Outcome{Held: held}, "held by you (#6)", "held by you (#6), but its commit is in main", "held by you (#6); " + cant},
		{Outcome{Held: held, Again: true}, "held by you (#6), then approved again; not in main yet",
			"held by you (#6), then approved again; its commit is in main", "held by you (#6), then approved again; " + cant},
		{Outcome{Merged: merged}, m, m + "; its commit is in main", m + "; " + cant},
		{Outcome{Held: held, Merged: merged}, "held by you (#6), then " + m, "held by you (#6), then " + m + "; its commit is in main", "held by you (#6), then " + m + "; " + cant},
		{Outcome{Held: &record.Entry{ID: 9}, Merged: merged}, m + ", then held by you (#9)", m + ", then held by you (#9), but its commit is in main", m + ", then held by you (#9); " + cant},
		{Outcome{Held: held, Next: true}, "held by you (#6), then approved again", "held by you (#6), then approved again", "held by you (#6), then approved again"},
	} {
		for got, want := range map[string]string{c.o.Text("main", false, nil): c.not, c.o.Text("main", true, nil): c.in, c.o.Text("main", false, errors.New("no branch")): c.unknown} {
			if got != want {
				t.Errorf("%+v:\n got %q\nwant %q", c.o, got, want)
			}
		}
	}
}
