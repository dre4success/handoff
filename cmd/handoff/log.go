package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/dre4success/handoff/internal/gitx"
	"github.com/dre4success/handoff/internal/record"
	"github.com/dre4success/handoff/internal/status"
)

// cmdLog shows one item: how it stands, then every entry on it, a line each
// (row 123). It only reads, and like show it needs no role.
func (a *app) cmdLog(args []string) (int, error) {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	pos, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(pos) != 1 {
		return 0, errors.New("give one item, such as handoff log W31")
	}
	item := pos[0]
	if checkItem(item) != nil {
		return 0, fmt.Errorf("%q is not an item's name", item)
	}
	if err := a.open(); err != nil {
		return 0, err
	}
	snap, err := a.store.Load()
	if err != nil {
		return 0, err
	}
	a.warn(snap)
	on := func(es []record.Entry) []record.Entry {
		var out []record.Entry
		for _, e := range es {
			if e.Item == item {
				out = append(out, e)
			}
		}
		return out
	}
	entries, unverified := on(snap.Entries), on(snap.Unverified)
	if len(entries)+len(unverified) == 0 {
		return 0, fmt.Errorf("no entry is on %s", item)
	}
	w := a.stdout
	a.printStanding(w, status.Compute(snap.Entries), item)
	if len(unverified) > 0 {
		fmt.Fprintf(w, "This leaves out what is marked unverified below: the hash chain fails at line %d.\n", snap.Broken.Line)
	}
	fmt.Fprintln(w, "\nEntries (UTC):")
	line := func(e record.Entry, mark string) {
		at := "(no time read)  "
		if t, err := time.Parse(time.RFC3339, e.TS); err == nil {
			at = t.UTC().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "  %s  %s%s\n", at, mark, status.OneLine(status.Summary(e)))
	}
	for _, e := range entries {
		line(e, "")
	}
	for _, e := range unverified {
		line(e, "UNVERIFIED ")
	}
	return exitOK, nil
}

// printStanding says how an item stands: each requester's work under way, or
// its latest, with each request and whether the work is approved and in main.
func (a *app) printStanding(w io.Writer, st *status.Status, item string) {
	works := st.WorkOn(item)
	if len(works) == 0 {
		// Not that there is no commit, which the record can't know.
		fmt.Fprintf(w, "%s: no review request recorded\n", item)
	}
	for _, k := range works {
		if k.Older && !a.unmerged(k) {
			continue
		}
		fmt.Fprintf(w, "%s @ %.12s, from %s: %s%s\n", item, k.Commit, k.From, k.Standing(), a.inMain(k))
		for _, r := range k.Requests {
			fmt.Fprintf(w, "  %s\n", r.Line())
		}
	}
	for _, why := range st.GoAheadBlocks(item) {
		fmt.Fprintf(w, "A go-ahead can't approve %s as it stands: %s\n", item, why)
	}
	for _, q := range st.Questions(item) {
		fmt.Fprintf(w, "Waits for the operator's answer: %s\n", status.OneLine(status.Summary(q)))
	}
}

// unmerged says whether approved work its requester has gone on from is still
// to merge, as the inbox lists it: approved since tracking began, and not in
// main as far as git can tell (the reviewer, #1000).
func (a *app) unmerged(k *status.Work) bool {
	if k.Approval.By.ID <= a.tracked() {
		return false
	}
	in, err := gitx.IsAncestor(a.repoRoot(), k.Commit, a.mainRef())
	return err != nil || !in
}

// inMain is what git says of work that was approved, for the end of its
// line. Work not approved says nothing of main: its commit being there
// isn't this record's doing.
func (a *app) inMain(k *status.Work) string {
	if k.Approval == nil && k.Held == nil || k.Live {
		return ""
	}
	in, err := gitx.IsAncestor(a.repoRoot(), k.Commit, a.mainRef())
	switch {
	case k.Held != nil && err == nil && !in:
		return ""
	case k.Held != nil && in:
		return "; its commit is in " + a.cfg.Main + " all the same"
	case err != nil:
		return "; can't tell whether it is in " + a.cfg.Main + ": " + err.Error()
	case in:
		return "; in " + a.cfg.Main
	}
	return "; not in " + a.cfg.Main + " yet"
}
