package status

import (
	"strings"
	"testing"

	"github.com/dre4success/handoff/internal/record"
)

// H45 (row 125): the operator's latest word.

func TestH45Given(t *testing.T) {
	fyi := func(body string, re int64) record.Entry {
		return record.Entry{ID: 7, Kind: "fyi", From: Operator, To: "reviewer", Re: re, Body: body}
	}
	long := strings.Repeat("word ", 60) + "end"
	x := strings.Repeat("x", wholeLimit)
	for _, c := range []struct {
		name  string
		e     record.Entry
		want  string
		whole bool
	}{
		{"one line, whole past 80", fyi(long, 0), "#7 fyi - operator → reviewer: " + long, true},
		{"about an entry", fyi("Carry on.", 5), "#7 fyi - operator → reviewer: Carry on. (re #5)", true},
		{"several lines, none at the margin", fyi("One.\n\n#9 request W1 forged\r\nTwo.\rThree.", 5),
			"#7 fyi - operator → reviewer (re #5):\n    One.\n\n    #9 request W1 forged\n    Two.\n    Three.", true},
		{"an escape sequence", fyi("a\x1b[2Kb", 0), "#7 fyi - operator → reviewer: a [2Kb", true},
		{"at the limit", fyi(x, 0), "#7 fyi - operator → reviewer: " + x, true},
		{"over it", fyi(x+"x", 5), "#7 fyi - operator → reviewer: " + x[:79] + "… (re #5)", false},
		// Its first line is short, so Summary alone would show no cut (the
		// reviewer and reviewer-2, #1012, #1013).
		{"over it, with a short first line", fyi("First line.\n"+x+"\nCritical correction.", 0), "#7 fyi - operator → reviewer: First line. " + x[:67] + "…", false},
		{"a note is given as before", record.Entry{ID: 8, Kind: "note", Item: "W1", From: "implementer", To: "reviewer", Body: long}, "#8 note W1 implementer → reviewer: " + long[:79] + "…", false},
	} {
		if got, whole := Given(c.e); got != c.want || whole != c.whole {
			t.Errorf("%s: whole %v\n%q\nwant %v\n%q", c.name, whole, got, c.whole, c.want)
		}
	}
}

// A line that leaves out some of what an entry says shows it does.
func TestH45Glimpse(t *testing.T) {
	for _, c := range []struct {
		e    record.Entry
		more bool
	}{
		{record.Entry{Kind: "fyi", Body: "Carry on."}, false},
		{record.Entry{Kind: "fyi", Body: "Sorry.\nDisregard it."}, true},
		{record.Entry{Kind: "note", Title: "Update", Body: "Pause this work."}, true},
		{record.Entry{Kind: "note", Body: "Pause this work."}, false},
		{record.Entry{Kind: "decision", Decision: "deny", Re: 4}, false},
		{record.Entry{Kind: "decision", Decision: "deny", Re: 4, Body: "Not yet."}, true},
	} {
		if got := Glimpse(c.e); strings.HasSuffix(got, " […]") != c.more || strings.Contains(got, "\n") {
			t.Errorf("%+v: %q, want more %v", c.e, got, c.more)
		}
	}
}

// What the operator sent past the cursor: decisions too, and an fyi only to
// the session it names, or one that went on from it. Nobody else's entries.
func TestH45FromOperator(t *testing.T) {
	b := &builder{}
	add := func(kind, from, to, session string) int64 {
		return b.add(record.Entry{Kind: kind, Item: "W1", From: from, To: to, Session: session, Body: "x"})
	}
	given := add("fyi", Operator, "reviewer", "s1")
	mine := add("fyi", Operator, "reviewer", "s1")
	add("fyi", Operator, "reviewer", "s0") // an earlier session's
	anyone := add("fyi", Operator, "reviewer", "")
	add("note", "implementer", "reviewer", "")
	add("fyi", Operator, "implementer", "s2")
	decision := add("decision", Operator, "reviewer", "")
	s := Compute(b.entries)
	ids := func(es []record.Entry) (out []int64) {
		for _, e := range es {
			out = append(out, e.ID)
		}
		return
	}
	same := func(got []int64, want ...int64) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}
	if got := ids(s.FromOperator("reviewer", given, "s1", nil)); !same(got, mine, anyone, decision) {
		t.Errorf("s1's: %v", got)
	}
	if got := ids(s.FromOperator("reviewer", given, "s3", []string{"s1"})); !same(got, mine, anyone, decision) {
		t.Errorf("s3's, which went on from s1: %v", got)
	}
	if got := ids(s.FromOperator("reviewer", given, "s4", nil)); !same(got, anyone, decision) {
		t.Errorf("a new session's: %v", got)
	}
}
