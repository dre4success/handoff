package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// approvedAway asks both reviewers about item at commit, and both approve:
// the line back gives it, but for its outcome.
func (r *repo) approvedAway(t *testing.T, item, commit string) string {
	t.Helper()
	// Each ask says something new: the same post again is the one there is.
	title := fmt.Sprintf("%s, after #%d", item, len(r.snap(t).Entries))
	out := r.ok(t, "implementer", "post", "--item", item, "--to", "reviewer,reviewer-2", "--commit", commit, "--title", title, "--body", r.body(t, "b"))
	var ids []string
	for i, l := range strings.Split(strings.TrimSpace(out), "\n") {
		ids = append(ids, idOf(t, l))
		r.ok(t, []string{"reviewer", "reviewer-2"}[i], "reply", ids[i], "--verdict", "APPROVE", "--commit", commit, "--body", r.body(t, "ok"))
	}
	return "  " + item + " @ " + commit[:12] + " from implementer (#" + ids[0] + ", #" + ids[1] + "): "
}

func (r *repo) hold(t *testing.T, item string) string {
	t.Helper()
	if out, err := r.atTerminal(t, "", []step{{"[y/N]", "y"}}, "decide", item, "--deny"); err != nil {
		t.Fatalf("hold %s: %v\n%s", item, err, out)
	}
	es := r.snap(t).Entries
	return fmt.Sprintf("#%d", es[len(es)-1].ID)
}

// back says what became of each approval, not of each item: one item can be
// approved twice in one spell away, even at one commit, with two outcomes.
func TestH49BackSaysWhatBecameOfEachApproval(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.away(t, "Merge when the reviewers approve.")
	var want []string
	want = append(want, r.approvedAway(t, "W3", r.commitA)+"held by you ("+r.hold(t, "W3")+"), but its commit is in main")
	inMain := r.approvedAway(t, "W1", r.commitA)
	r.mergeMain(t, r.commitA)
	want = append(want, inMain+"in main")
	first := r.approvedAway(t, "W1", r.commitB) // then held, asked again and approved
	want = append(want, first+"held by you ("+r.hold(t, "W1")+"), then approved again", r.approvedAway(t, "W1", r.commitB)+"not in main yet")
	want = append(want, r.approvedAway(t, "W2", r.commitB)+"held by you ("+r.hold(t, "W2")+")")
	squashed := r.approvedAway(t, "W4", r.commitB)
	r.ok(t, "implementer", "merged", "W4", r.commitA)
	es := r.snap(t).Entries
	want = append(want, squashed+"recorded by implementer as merged, as "+r.commitA[:12]+fmt.Sprintf(" (#%d)", es[len(es)-1].ID))
	out, err := r.atTerminal(t, "", nil, "back")
	if err != nil || !strings.Contains(out, "\r\napproved while you were away:\r\n"+strings.Join(want, "\r\n")+"\r\n") {
		t.Fatalf("back: %v\n%s\nwant:\n%s", err, out, strings.Join(want, "\n"))
	}
}

// Git failing neither stops back nor passes for an answer.
func TestH49BackWhenGitCantTell(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.away(t, "Merge when the reviewers approve.")
	line := r.approvedAway(t, "W1", r.commitA)
	cfg := filepath.Join(r.dir, ".handoff", "config.json")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(strings.Replace(string(b), `"main": "main"`, `"main": "gone"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := r.atTerminal(t, "", nil, "back")
	if err != nil || !strings.Contains(out, line+"can't tell whether it is in gone: ") || strings.Contains(out, "yet") {
		t.Fatalf("back: %v\n%s", err, out)
	}
	es := r.snap(t).Entries
	if e := es[len(es)-1]; e.Kind != "back" {
		t.Fatalf("the last entry is %+v", e)
	}
}

// heldThenByHand has the go-ahead approve W1 at commitA, the operator hold it, and
// then approve it again by hand. It returns the go-ahead's line, and the hold's.
func (r *repo) heldThenByHand(t *testing.T) (line, held string) {
	t.Helper()
	r.away(t, "Merge when the reviewers approve.")
	line = r.approvedAway(t, "W1", r.commitA)
	held = "held by you (" + r.hold(t, "W1") + ")"
	r.ok(t, "implementer", "post", "--item", "W1", "--to", "reviewer,reviewer-2", "--commit", r.commitA, "--title", "again", "--body", r.body(t, "b"))
	r.ok(t, "reviewer", "reply", "7", "--verdict", "APPROVE", "--commit", r.commitA, "--body", r.body(t, "ok"))
	r.ok(t, "implementer", "withdraw", "8")
	if out, err := r.atTerminal(t, "", []step{{"[y/N]", "y"}}, "decide", "7", "--approve"); err != nil {
		t.Fatalf("by hand: %v\n%s", err, out)
	}
	return line, held
}

// Work approved again by hand has no line of its own, so the go-ahead's says
// how that ended, held or in main, and doesn't claim it (the reviewer, #1090).
func TestH49BackAfterAnApprovalByHand(t *testing.T) {
	t.Parallel()
	for _, again := range []bool{true, false} {
		r := newRepo(t)
		line, held := r.heldThenByHand(t)
		want := line + held + ", then approved again; its commit is in main"
		if again {
			want = line + "held by you (" + r.hold(t, "W1") + ")"
		} else {
			r.mergeMain(t, r.commitA)
		}
		out, err := r.atTerminal(t, "", nil, "back")
		if err != nil || !strings.Contains(out, "\r\napproved while you were away:\r\n"+want+"\r\n") || strings.Count(out, "  W1 @ ") != 1 {
			t.Errorf("held again %v: back: %v\n%s\nwant %s", again, err, out, want)
		}
	}
}

// Asked about once more after that, and answered with CHANGES, it isn't
// approved now, which back says whatever git answers (the reviewer, #1096).
func TestH49BackWhenAskedAgainSince(t *testing.T) {
	t.Parallel()
	for _, gone := range []bool{true, false} {
		r := newRepo(t)
		line, held := r.heldThenByHand(t)
		re := idOf(t, r.ok(t, "implementer", "post", "--item", "W1", "--to", "reviewer", "--commit", r.commitA, "--title", "once more", "--body", r.body(t, "look again")))
		r.ok(t, "reviewer", "reply", re, "--verdict", "CHANGES", "--commit", r.commitA, "--body", r.body(t, "no"))
		want := line + held + ", then approved again, then asked about again, and not approved as it stands; "
		if gone {
			mustGit(t, r.dir, "branch", "-m", "main", "trunk")
			want += "can't tell whether it is in main: "
		} else {
			r.mergeMain(t, r.commitA)
			want += "its commit is in main\r\n"
		}
		if out, err := r.atTerminal(t, "", nil, "back"); err != nil || !strings.Contains(out, want) {
			t.Errorf("main gone %v: back: %v\n%s\nwant %s", gone, err, out, want)
		}
	}
}

// A merge its requester recorded and what git says are told apart, and
// neither hides the other (the reviewer, #1090).
func TestH49BackARecordedMergeAndGit(t *testing.T) {
	t.Parallel()
	for _, gone := range []bool{true, false} {
		r := newRepo(t)
		r.away(t, "Merge when the reviewers approve.")
		line := r.approvedAway(t, "W1", r.commitB)
		r.mergeMain(t, r.commitA)
		r.ok(t, "implementer", "merged", "W1", r.commitA)
		want := line + "recorded by implementer as merged, as " + r.commitA[:12] + " (#6); "
		if gone {
			mustGit(t, r.dir, "branch", "-m", "main", "trunk")
			want += "can't tell whether it is in main: "
		} else {
			r.mergeMain(t, r.commitB)
			want += "its commit is in main\r\n"
		}
		if out, err := r.atTerminal(t, "", nil, "back"); err != nil || !strings.Contains(out, want) {
			t.Errorf("main gone %v: back: %v\n%s\nwant %s", gone, err, out, want)
		}
	}
}
