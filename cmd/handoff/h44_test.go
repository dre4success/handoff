package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// H44 (row 123): handoff log <item> says how an item stands, then lists
// every entry on it. How each state reads is internal/status's to test.

func TestH44LogShowsHowAnItemStandsAndItsEntries(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.ok(t, "implementer", "note", "--item", "W1", "--to", "reviewer", "--title", "An idea", "--body", r.body(t, "what do you think?"))
	r.request(t, "W2", r.commitB) // another item's, never shown
	head := func(role, item string) string {
		t.Helper()
		out, _, _ := strings.Cut(r.ok(t, role, "log", item), "\n\nEntries (UTC):\n")
		return out
	}
	// It needs no role, as show doesn't, and any role may run it.
	for _, role := range []string{"", "implementer", "reviewer-2"} {
		if got := head(role, "W1"); got != "W1: no review request recorded" {
			t.Fatalf("log of an item with a note alone, as %q:\n%s", role, got)
		}
	}
	req := r.request(t, "W1", r.commitA)
	at := "W1 @ " + r.commitA[:12] + ", from implementer: "
	if got, want := head("", "W1"), at+"not approved; waits for reviewer\n  #"+req+" to reviewer: not picked up yet"; got != want {
		t.Fatalf("log, in review:\n%s\nwant:\n%s", got, want)
	}
	r.ok(t, "reviewer", "reply", req, "--verdict", "APPROVE", "--commit", r.commitA, "--body", r.body(t, "ok"))
	if out, err := r.atTerminal(t, "", []step{{"[y/N]", "y"}}, "decide", req, "--approve"); err != nil {
		t.Fatalf("decide: %v\n%s", err, out)
	}
	if got := head("", "W1"); !strings.HasPrefix(got, at+"approved by the operator (#5); not in main yet\n") {
		t.Fatalf("log, approved:\n%s", got)
	}
	r.mergeMain(t, r.commitA)
	n, before := len(r.snap(t).Entries), r.record(t)
	out := r.ok(t, "", "log", "W1")
	if !strings.HasPrefix(out, at+"approved by the operator (#5); in main\n") {
		t.Fatalf("log, merged:\n%s", out)
	}
	_, list, _ := strings.Cut(out, "\n\nEntries (UTC):\n")
	lines := strings.Split(strings.TrimRight(list, "\n"), "\n")
	es := r.snap(t).Entries
	stamp := func(i int) string { return "  " + es[i].TS[:10] + " " + es[i].TS[11:16] + "  " }
	want := []string{
		stamp(0) + "#1 note W1 implementer → reviewer: An idea",
		stamp(2) + "#3 request W1 implementer → reviewer: " + es[2].Title + " @ " + r.commitA[:12],
		stamp(3) + "#4 reply W1 reviewer → implementer: APPROVE on #3 @ " + r.commitA[:12],
		stamp(4) + "#5 decision W1 operator → implementer: approve #3",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("log's entries:\n%s\nwant:\n%s", list, strings.Join(want, "\n"))
	}
	if len(es) != n || r.record(t) != before {
		t.Fatal("log wrote to the record")
	}

	r.refused(t, "", "no entry is on W9", "log", "W9")
	r.refused(t, "", "give one item, such as handoff log W31", "log")
	r.refused(t, "", "give one item, such as handoff log W31", "log", "W1", "W2")
	r.refused(t, "", `"W 1" is not an item's name`, "log", "W 1")
}

// Held work, work held and in main all the same, and git unable to say are
// told apart; and work never approved says nothing of main.
func TestH44LogTellsWhatBecameOfApprovedWork(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.request(t, "W2", r.commitA)
	req := r.decided(t, "W1", r.commitA)
	first := func(item string) string {
		t.Helper()
		line, _, _ := strings.Cut(r.ok(t, "", "log", item), "\n")
		return line
	}
	cfg := filepath.Join(r.dir, ".handoff", "config.json")
	old, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(strings.Replace(string(old), `"main": "main"`, `"main": "gone"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := first("W1"); !strings.Contains(got, "; can't tell whether it is in gone: ") {
		t.Fatalf("log, with no main branch: %s", got)
	}
	if err := os.WriteFile(cfg, old, 0o600); err != nil {
		t.Fatal(err)
	}
	r.deny(t, nil, req)
	if got := first("W1"); !strings.Contains(got, ", then held by the operator (#") || !strings.HasSuffix(got, "): don't merge it") {
		t.Fatalf("log, held: %s", got)
	}
	r.mergeMain(t, r.commitA)
	if got := first("W1"); !strings.HasSuffix(got, "): don't merge it; its commit is in main all the same") {
		t.Fatalf("log, held and in main: %s", got)
	}
	if got := first("W2"); !strings.HasSuffix(got, "not approved; waits for reviewer") {
		t.Fatalf("log, in main and never approved: %s", got)
	}
}

// Entries a break withholds are listed and marked, and count for nothing in
// how the item stands.
func TestH44LogMarksUnverifiedEntries(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	req := r.request(t, "W1", r.commitA)
	f, err := os.OpenFile(filepath.Join(r.dir, ".handoff", "channel.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"v":1,"id":99,"ts":"2026-12-21T10:11:12Z","kind":"reply","item":"W1","from":"reviewer","to":"implementer","re":` + req + `,"verdict":"APPROVE","commit":"` + r.commitA + `","body":"forged","prev":"0000"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out := r.ok(t, "", "log", "W1")
	for _, want := range []string{"not approved; waits for reviewer\n  #" + req + " to reviewer: not picked up yet\n",
		"This leaves out what is marked unverified below: the hash chain fails at line 2.\n",
		"\n  2026-12-21 10:11  UNVERIFIED #99 reply W1 reviewer → implementer: APPROVE on #" + req} {
		if !strings.Contains(out, want) {
			t.Fatalf("log of a broken record lacks %q:\n%s", want, out)
		}
	}
}

func TestH44TheBriefNamesLog(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	line, first := "\nTo see how an item stands and every entry on it: `", " It shows the other reviewers' verdicts too, so reply to a request before you run it on that item.\n"
	if b := r.ok(t, "implementer", "brief"); !strings.Contains(b, line) || !strings.Contains(b, "handoff log <item>`.\n") || strings.Contains(b, first) {
		t.Fatalf("the implementer's brief:\n%s", b)
	}
	if b := r.ok(t, "reviewer", "brief"); !strings.Contains(b, line) || !strings.Contains(b, "handoff log <item>`."+first) {
		t.Fatalf("the reviewer's brief:\n%s", b)
	}
}

// A line break in a damaged entry's title doesn't leave part of it unmarked
// (the reviewer, #1000).
func TestH44ADamagedTitleStaysOnItsMarkedLine(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.ok(t, "implementer", "post", "--item", "W1", "--to", "reviewer", "--commit", r.commitA, "--title", "first X second", "--body", r.body(t, "x"))
	p := filepath.Join(r.dir, ".handoff", "channel.jsonl")
	old, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, br := range []string{`\n`, `\r`, `\r\n`, `\u2028`, `\u001b[2K`} {
		if err := os.WriteFile(p, []byte(strings.Replace(string(old), "first X second", "first"+br+"second", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		_, list, _ := strings.Cut(r.ok(t, "", "log", "W1"), "Entries (UTC):\n")
		if strings.Count(list, "\n") != 1 || strings.ContainsAny(list, "\r\u2028\x1b") || !strings.Contains(list, "UNVERIFIED #1 request W1 implementer → reviewer: first") || !strings.Contains(list, "second @ ") {
			t.Errorf("a title with %s:\n%q", br, list)
		}
	}
}

// Approved work the requester has gone on from shows until it is in main, as
// the inbox lists it.
func TestH44LogShowsOlderWorkStillToMerge(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.decided(t, "W1", r.commitA)
	r.request(t, "W1", r.commitB)
	a, b := "W1 @ "+r.commitA[:12]+", from implementer: approved by the operator (#3); not in main yet\n", "W1 @ "+r.commitB[:12]+", from implementer: not approved; waits for reviewer\n"
	if out := r.ok(t, "", "log", "W1"); !strings.HasPrefix(out, a) || !strings.Contains(out, "\n"+b) || r.toMerge(t) == "" {
		t.Fatalf("log, A to merge and B in review:\n%s", out)
	}
	r.mergeMain(t, r.commitA)
	if out := r.ok(t, "", "log", "W1"); !strings.HasPrefix(out, b) || r.toMerge(t) != "" {
		t.Fatalf("log, A merged:\n%s", out)
	}
}
