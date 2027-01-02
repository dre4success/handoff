package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dre4success/handoff/internal/record"
	"github.com/dre4success/handoff/internal/wait"
)

// H54 (row 143): an idea is talked over before anyone has a role.

// say writes text as a peer's note, and returns the receipt.
func (r *repo) say(t *testing.T, sess []string, text string, args ...string) string {
	t.Helper()
	return r.as(t, sess, append([]string{"note", "--body", r.body(t, text)}, args...)...)
}

// gets runs one listener of role for a second, and returns what it was given.
func (r *repo) gets(t *testing.T, sess []string, role string) string {
	t.Helper()
	res := r.run(t, "", "", sess, "wait", "--for", role, "--timeout", "1s")
	if res.code != 0 && res.code != 3 {
		t.Fatalf("wait --for %s: exit %d\n%s%s", role, res.code, res.out, res.err)
	}
	return res.out
}

func (r *repo) readBinding(t *testing.T, id string) binding {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.dir, ".handoff", "sessions", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var b binding
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

// saidAgo writes a peer's note as if it had been written ago.
func (r *repo) saidAgo(t *testing.T, ago time.Duration, kind, item, from string, to ...string) record.Entry {
	t.Helper()
	st := r.store()
	st.Now = func() time.Time { return time.Now().Add(-ago) }
	e, _, err := st.Append(func(snap *record.Snapshot) (*record.Entry, *record.Entry, error) {
		return &record.Entry{Kind: kind, Item: item, From: from, To: strings.Join(to, ", "), Panel: to, Body: fmt.Sprintf("what %s says, %d", from, snap.NextID())}, nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func want(t *testing.T, what, got string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			t.Errorf("%s doesn't say %q:\n%s", what, p, got)
		}
	}
}

// The whole of it: three sessions join on the same words, one passes the idea
// on and sums up, the roles are given after, and nothing is left in the
// project's roles. The next discussion is a new one.
func TestH54AnIdeaIsTalkedOverBeforeAnyoneHasARole(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	cfg := filepath.Join(r.dir, ".handoff", "config.json")
	before, _ := os.ReadFile(cfg)
	a, b, c := claude("s-a", cli(t)), codex("s-b"), claude("s-c", cli(t))

	out := r.as(t, a, "join")
	want(t, "the first join", out, "You are in the discussion in ", ", as peer-1, on IDEA.\n", "with no role yet. The operator decides, and gives roles after it.",
		"Write no code, change nothing in the project and ask for no review until the operator gives you a role.",
		"A role isn't a go-ahead to build: start once the operator says what to build.",
		"The discussion on IDEA now: you are peer-1. No one else has joined yet. Nothing has been said.\n", "Now tell the operator that you've joined, as peer-1, and who else is in.\n")
	for _, not := range []string{" post --as", " claim --as", "Merge only on approve", "needs my review"} {
		if strings.Contains(out, not) {
			t.Errorf("a peer's brief says %q:\n%s", not, out)
		}
	}
	r.refusedIn(t, a, "no one else is in the discussion on IDEA now, so nothing was written. Tell the operator", "note", "--body", r.body(t, "the idea"))
	r.as(t, b, "join")
	want(t, "the third join", r.as(t, c, "join"), "as peer-3, on IDEA", "now: you are peer-3. peer-1 and peer-2 are in it too.")
	want(t, "joining again", r.as(t, b, "join"), "You are in the discussion already in ", "as peer-2, on IDEA")
	if n := len(r.snap(t).Entries); n != 0 {
		t.Fatalf("joining wrote %d entries", n)
	}

	want(t, "the idea's receipt", r.say(t, a, "An app that waters plants.", "--title", "Idea"),
		"posted #1 note IDEA → peer-2 and peer-3\nWritten so far: peer-1 1, peer-2 none, peer-3 none.\nYou wrote first, so you sum up. Tell the operator who this reached")
	want(t, "peer-2's receipt", r.say(t, b, "Start with one plant."), "posted #2 note IDEA → peer-1 and peer-3\n", "\npeer-1 sums up.\n")
	r.refusedIn(t, b, "you said this already, in #2; nothing written", "note", "--body", r.body(t, "Start with one plant."))
	if got := r.gets(t, c, "peer-3"); got != "#1 note IDEA peer-1 → peer-2, peer-3: Idea\n#2 note IDEA peer-2 → peer-1, peer-3: Start with one plant.\n" {
		t.Errorf("peer-3 was given:\n%s", got)
	}
	if got := r.gets(t, a, "peer-1"); got != "#2 note IDEA peer-2 → peer-1, peer-3: Start with one plant.\n" {
		t.Errorf("peer-1 was given, its own among it or not all:\n%s", got)
	}
	r.say(t, c, "I'd object.", "--re", "2")
	want(t, "the host's receipt", r.say(t, a, "My view."), "\nYou sum up.\n")
	r.say(t, a, "We agree.", "--summary")
	e := r.snap(t).Entries
	if last := e[len(e)-1]; len(e) != 5 || last.Kind != "summary" || !slices.Equal(last.Panel, []string{"peer-2", "peer-3"}) {
		t.Errorf("%d entries, the last %+v", len(e), last)
	}
	if log := r.ok(t, "", "log", "IDEA"); strings.Count(log, "\n  ") != 5 {
		t.Errorf("the log isn't a line for each thing said:\n%s", log)
	}
	home := r.h(t, "").out
	want(t, "handoff", home, "in discussion, on IDEA:\n  peer-1, peer-2 and peer-3; peer-1 summed up: handoff show 5\n")

	r.as(t, a, "role", "reviewer")
	r.as(t, b, "role", "implementer")
	want(t, "a role after it", r.as(t, c, "role", "reviewer-2"), "You are now reviewer-2 in ")
	r.as(t, b, "post", "--item", "W1", "--to", "reviewer,reviewer-2", "--commit", r.commitA, "--title", "T", "--body", r.body(t, "b"))
	if after, _ := os.ReadFile(cfg); string(after) != string(before) {
		t.Errorf("config.json changed:\n%s", after)
	}
	if home := r.h(t, "").out; strings.Contains(home, "peer-") {
		t.Errorf("a discussion with no one in it is still shown:\n%s", home)
	}
	// IDEA is over, though it ended just now: no one is in it. No name is
	// given twice.
	want(t, "the next discussion", r.as(t, claude("s-d", cli(t)), "join"), "as peer-4, on IDEA-2", "No one else has joined yet. Nothing has been said.")
}

// Nothing can be asked for, answered or approved from a discussion, and no
// one outside it writes to it or acts as one of its peers.
func TestH54APeerOnlyTalks(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	a, b, impl := claude("s-a", cli(t)), claude("s-b", cli(t)), claude("s-i", cli(t))
	r.as(t, impl, "role", "implementer")
	id := r.request(t, "W1", r.commitA)
	r.as(t, a, "join")
	r.as(t, b, "join")
	body := r.body(t, "b")
	for _, args := range [][]string{
		{"post", "--item", "W2", "--to", "reviewer", "--commit", r.commitB, "--title", "T", "--body", body},
		{"claim", id},
		{"reply", id, "--verdict", "APPROVE", "--commit", r.commitA, "--body", body},
		{"withdraw", id},
		{"merged", "W1", r.commitA},
	} {
		r.refusedIn(t, a, "you're in a discussion, as peer-1, with no role", args...)
	}
	for _, to := range []string{"peer-2", "operator", "implementer"} {
		r.refusedIn(t, a, "leave out --to", "note", "--to", to, "--body", body)
	}
	r.refusedIn(t, a, "leave out --key", "note", "--key", "k", "--body", body)
	r.refusedIn(t, a, "your discussion is on IDEA, not W1", "note", "--item", "W1", "--body", body)
	r.refusedIn(t, a, "isn't in your discussion", "note", "--re", id, "--body", body)
	r.refusedIn(t, a, "decide is the operator's", "decide", id, "--approve")
	r.refusedIn(t, impl, "peer-1 is in a discussion, with no role", "note", "--item", "W1", "--to", "peer-1", "--body", body)
	r.refusedIn(t, impl, "peer-1 is in a discussion, with no role", "post", "--item", "W2", "--to", "reviewer,peer-1", "--commit", r.commitB, "--title", "T", "--body", body)
	r.refusedIn(t, impl, "--summary sums up a discussion", "note", "--item", "W1", "--to", "reviewer", "--summary", "--body", body)
	r.refusedIn(t, claude("s-x", cli(t)), "leave out --as and HANDOFF_ROLE", "note", "--as", "peer-1", "--body", body)
	r.refused(t, "peer-1", "leave out --as and HANDOFF_ROLE", "note", "--body", body)
	r.refusedIn(t, b, "only peer-1's own session waits for it", "wait", "--for", "peer-1", "--timeout", "1s")
	for _, args := range [][]string{{"role", "peer-2"}, {"roles", "add", "peer-7"}} {
		r.refusedIn(t, impl, "is a name handoff gives a session that joins a discussion", args...)
	}
	if n := len(r.snap(t).Entries); n != 1 {
		t.Errorf("%d entries; the refusals wrote some", n)
	}
	if b := r.readBinding(t, "s-i"); b.Role != "implementer" {
		t.Errorf("the implementer's binding is %+v", b)
	}
}

// A session with a role keeps it, and nothing of it changes; so does one
// whose settings fix its role. The operator's terminal is no session.
func TestH54ASessionWithARoleStaysAsItIs(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	for _, role := range []string{"reviewer", "spare"} {
		s := claude("s-"+role, cli(t))
		r.as(t, s, "role", role)
		before := r.readBinding(t, "s-"+role)
		r.refusedIn(t, s, "this session is "+role+" in ", "join")
		after := r.readBinding(t, "s-"+role)
		if after.Role != role || after.Gen != before.Gen || after.Talk != nil {
			t.Errorf("%s's binding changed: %+v", role, after)
		}
	}
	if res := r.run(t, "reviewer-2", "", claude("s-f", cli(t)), "join"); res.code != 2 || !strings.Contains(res.err, "settings fix its role to reviewer-2") {
		t.Errorf("a fixed role: exit %d\n%s", res.code, res.err)
	}
	r.refused(t, "", `tell each session "join the discussion"`, "join")
}

// Sessions told at the same moment get a name each, and one discussion.
func TestH54JoiningAtOnce(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	const n = 8
	var wg sync.WaitGroup
	outs := make([]string, n)
	for i := range n {
		s := claude(fmt.Sprintf("s-%d", i), cli(t))
		wg.Go(func() { outs[i] = r.run(t, "", "", s, "join").out })
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, o := range outs {
		m := regexp.MustCompile(`, as (peer-\d+), on IDEA\.\n`).FindStringSubmatch(o)
		if m == nil || seen[m[1]] {
			t.Fatalf("no name of its own in IDEA:\n%s", o)
		}
		seen[m[1]] = true
	}
}

// One that joins late reads what was said, and is given what comes after.
func TestH54ALateJoinerSeesTheIdea(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	a, b, c := claude("s-a", cli(t)), claude("s-b", cli(t)), claude("s-c", cli(t))
	r.as(t, a, "join")
	r.as(t, b, "join")
	r.say(t, a, "An app that waters plants.", "--title", "Idea")
	want(t, "the late join", r.as(t, c, "join"), "peer-1 and peer-2 are in it too. peer-1 sums up.\nWritten so far: peer-1 1, peer-2 none, peer-3 none.\n  #1 note peer-1: Idea\n")
	r.say(t, b, "My view.")
	if got := r.gets(t, c, "peer-3"); got != "#2 note IDEA peer-2 → peer-1, peer-3: My view.\n" {
		t.Errorf("the late one was given:\n%s", got)
	}
	want(t, "a peer's inbox", r.as(t, b, "inbox"), "inbox for peer-2\n", "  #1 note peer-1: Idea\n  #2 note peer-2: My view.\n")
}

// A discussion doesn't hang on one that says nothing, nor on one that sums
// up and is closed: whoever sums up is woken once, after 10 quiet minutes.
func TestH54TheOneWhoSumsUpIsWokenWhenItGoesQuiet(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	pid, end := cliEnds(t)
	a, b, c := claude("s-a", pid), claude("s-b", cli(t)), claude("s-c", cli(t))
	for _, s := range [][]string{a, b, c} {
		r.as(t, s, "join")
	}
	r.saidAgo(t, 20*time.Minute, "note", "IDEA", "peer-1", "peer-2", "peer-3")
	r.saidAgo(t, 9*time.Minute, "note", "IDEA", "peer-2", "peer-1", "peer-3")
	r.gets(t, a, "peer-1") // peer-2's note
	r.gets(t, b, "peer-2")
	r.gets(t, c, "peer-3")
	if got := r.gets(t, a, "peer-1"); got != "" {
		t.Errorf("woken 9 minutes after the last note:\n%s", got)
	}

	r = newRepo(t)
	for _, s := range [][]string{a, b, c} {
		r.as(t, s, "join")
	}
	r.saidAgo(t, 20*time.Minute, "note", "IDEA", "peer-1", "peer-2", "peer-3")
	r.saidAgo(t, 11*time.Minute, "note", "IDEA", "peer-2", "peer-1", "peer-3")
	r.gets(t, a, "peer-1")
	r.gets(t, b, "peer-2")
	r.gets(t, c, "peer-3")
	for _, x := range []struct {
		s    []string
		role string
	}{{b, "peer-2"}, {c, "peer-3"}} {
		if got := r.gets(t, x.s, x.role); got != "" {
			t.Errorf("%s, which doesn't sum up, was woken:\n%s", x.role, got)
		}
	}
	// By its hook, as a session with handoff's hooks is.
	res := r.run(t, "", hookIn("s-a", "Stop"), a, "hook", "listen", "--timeout", "2s")
	text := "Nothing has been written in the discussion on IDEA for 10 minutes. Written so far: peer-1 1, peer-2 1, peer-3 none. Sum up now with what there is, and say that peer-3 didn't write.\n"
	if res.code != 2 || !strings.Contains(res.err, "handoff: new for peer-1:\n"+text+"Act on it as your brief says. Listening starts again") {
		t.Errorf("the one who sums up: exit %d\n%s", res.code, res.err)
	}
	if got := r.gets(t, a, "peer-1"); got != "" {
		t.Errorf("woken twice for one silence:\n%s", got)
	}
	// It closes, having summed nothing up: the next to have written does.
	end()
	want(t, "the next one's wake", r.gets(t, b, "peer-2"), "Written so far: peer-2 1, peer-3 none. Sum up now with what there is, and say that peer-3 didn't write.")
	r.saidAgo(t, 11*time.Minute, "note", "IDEA", "peer-3", "peer-2")
	r.gets(t, b, "peer-2")
	want(t, "peer-2's wake", r.gets(t, b, "peer-2"), "Written so far: peer-2 1, peer-3 1. Sum up now with what there is.\n")
	r.saidAgo(t, 11*time.Minute, "note", "IDEA", "peer-2", "peer-3")
	r.saidAgo(t, 11*time.Minute, "summary", "IDEA", "peer-2", "peer-3")
	if got := r.gets(t, b, "peer-2"); got != "" {
		t.Errorf("woken after its summary:\n%s", got)
	}
}

// fyi reaches a discussion as one entry on its item; away doesn't, as a peer
// has nothing to be approved.
func TestH54FyiReachesTheDiscussion(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	_, notify := sink(t)
	a, b := claude("s-a", cli(t)), claude("s-b", cli(t))
	r.as(t, claude("s-i", cli(t)), "role", "implementer")
	r.as(t, a, "join")
	r.as(t, b, "join")
	out, err := r.atTerminalWith(t, notify, nil, "fyi", "An app that waters plants.")
	if err != nil {
		t.Fatalf("fyi: %v\n%s", err, out)
	}
	want(t, "fyi", out, "told implementer, peer-1 and peer-2 (#1, #2)\r\n", "the first of peer-1 and peer-2 to write sums up, in its chat; handoff shows which.")
	e := r.snap(t).Entries
	if len(e) != 2 || e[0].Item != "" || e[1].Item != "IDEA" || e[1].To != "peer-1, peer-2" {
		t.Fatalf("the entries: %+v", e)
	}
	for role, s := range map[string][]string{"peer-1": a, "peer-2": b} {
		if got := r.gets(t, s, role); got != "#2 fyi IDEA operator → peer-1, peer-2: An app that waters plants.\n" {
			t.Errorf("%s was given:\n%s", role, got)
		}
	}
	want(t, "the first to answer", r.say(t, b, "My view."), "You wrote first, so you sum up.")
	want(t, "handoff", r.h(t, "").out, "peer-1 and peer-2; peer-2 sums up. Written so far: peer-1 none, peer-2 1\n")
	out, err = r.atTerminalWith(t, notify, nil, "away", "Merge when approved.")
	if err != nil {
		t.Fatalf("away: %v\n%s", err, out)
	}
	want(t, "away", out, "told implementer (#", "those in a discussion aren't told: they have no role")
}

// A name is never given to another session: not that of one that only heard,
// whose cursor is past what it was given, nor that of one still there.
func TestH54ANameIsNeverGivenAgain(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	a, b, c := claude("s-a", cli(t)), claude("s-b", cli(t)), claude("s-c", cli(t))
	for _, s := range [][]string{a, b, c} {
		r.as(t, s, "join")
	}
	r.say(t, a, "An app that waters plants.")
	r.gets(t, c, "peer-3")
	r.as(t, c, "role", "reviewer")
	want(t, "the next to join", r.as(t, claude("s-d", cli(t)), "join"), "as peer-4, on IDEA.")
}

// A role already named as a peer stays that role, and an item IDEA already
// used stays as it is.
func TestH54NamesInUseAreLeftAlone(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	path := filepath.Join(r.dir, ".handoff", "config.json")
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), `"reviewer-2"`, `"peer-1"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	old := claude("s-old", cli(t))
	r.as(t, old, "role", "peer-1")
	r.ok(t, "implementer", "note", "--item", "IDEA", "--to", "peer-1", "--body", r.body(t, "for you alone"))
	s := claude("s-new", cli(t))
	want(t, "join", r.as(t, s, "join"), "as peer-2, on IDEA-2.\n", "No one else has joined yet.")
	r.as(t, claude("s-new-2", cli(t)), "join")
	want(t, "a note", r.say(t, s, "hello"), " → peer-3\n")
	r.as(t, old, "note", "--item", "IDEA", "--to", "implementer", "--body", r.body(t, "a private answer"))
	if e := r.snap(t).Entries; e[2].To != "implementer" || len(e[2].Panel) != 0 {
		t.Errorf("a role's note became a peer's: %+v", e[2])
	}
}

// A discussion left for a day is over. The next to join starts another,
// and one of the old, told to join again, goes to it under a new name.
func TestH54ADiscussionLeftIsOver(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	a, b, c := codex("s-a"), codex("s-b"), claude("s-c", cli(t))
	r.as(t, a, "join")
	r.as(t, b, "join")
	r.saidAgo(t, 25*time.Hour, "note", "IDEA", "peer-1", "peer-2")
	for _, id := range []string{"s-a", "s-b"} {
		b := r.readBinding(t, id)
		b.Talk.Joined = time.Now().Add(-25 * time.Hour).UTC().Format(time.RFC3339Nano)
		data, _ := json.Marshal(b)
		if err := os.WriteFile(filepath.Join(r.dir, ".handoff", "sessions", id+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want(t, "the next to join", r.as(t, c, "join"), "as peer-3, on IDEA-2", "No one else has joined yet.")
	r.refusedIn(t, a, "your discussion, on IDEA, is over; nothing written", "note", "--body", r.body(t, "x"))
	if home := r.h(t, "").out; strings.Contains(home, "peer-1") || !strings.Contains(home, "on IDEA-2:\n  peer-3;") {
		t.Errorf("handoff shows the old one:\n%s", home)
	}
	want(t, "joining again", r.as(t, a, "join"), "You are in the discussion in ", "as peer-4, on IDEA-2", "peer-3 is in it too.")
	want(t, "a note", r.say(t, c, "hello"), " → peer-4\n")
}

// A discussion summed up is over once someone who wrote in it has gone on,
// as to a role, though one that said nothing is still in it. Until then a
// late one joins it.
func TestH54ASummedUpDiscussionEndsWithItsFirstRole(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	a, b := claude("s-a", cli(t)), claude("s-b", cli(t))
	r.as(t, a, "join")
	r.as(t, b, "join")
	r.as(t, codex("s-silent"), "join")
	r.say(t, a, "An app that waters plants.")
	r.say(t, b, "My view.")
	r.say(t, a, "We agree.", "--summary")
	want(t, "a late join", r.as(t, codex("s-late"), "join"), "as peer-4, on IDEA.\n")
	want(t, "handoff before", r.h(t, "").out, "on IDEA:\n  peer-1, peer-2, peer-3 and peer-4; peer-1 summed up")
	r.as(t, b, "role", "implementer")
	if home := r.h(t, "").out; strings.Contains(home, "peer-") {
		t.Errorf("handoff still shows it:\n%s", home)
	}
	want(t, "the next idea", r.as(t, claude("s-c", cli(t)), "join"), "as peer-5, on IDEA-2.\n", "No one else has joined yet. Nothing has been said.")
}

// Nor does one that wrote nothing keep a discussion going once all who wrote
// have roles, with no summary. One of them closed is another matter: the
// others have the idea, and go on.
func TestH54ADiscussionEndsWithItsWriters(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	pid, end := cliEnds(t)
	a, b, c := claude("s-a", pid), claude("s-b", cli(t)), codex("s-c")
	for _, s := range [][]string{a, b, c} {
		r.as(t, s, "join")
	}
	want(t, "handoff, before", r.h(t, "").out, "peer-1, peer-2 and peer-3; no one has written yet\n")
	r.say(t, a, "An app that waters plants.")
	end()
	want(t, "handoff, once it closed", r.h(t, "").out, "peer-2 and peer-3; whoever wrote has closed. Tell any of these to go on with it\n")
	want(t, "a view after the host closed", r.say(t, b, "My view."), " → peer-3\n", "You wrote first, so you sum up.")
	r.as(t, b, "role", "reviewer")
	want(t, "with a closed one that wrote", r.as(t, codex("s-d"), "join"), "as peer-4, on IDEA.\n")

	r = newRepo(t)
	a = claude("s-a", cli(t))
	for _, s := range [][]string{a, b, c} {
		r.as(t, s, "join")
	}
	r.say(t, a, "An app that waters plants.")
	r.as(t, b, "role", "reviewer")
	want(t, "with the one that wrote still in", r.as(t, b, "role"), "You are reviewer in ")
	r.as(t, a, "role", "implementer")
	want(t, "the next idea", r.as(t, codex("s-d"), "join"), "as peer-4, on IDEA-2.\n", "No one else has joined yet.")
}

// What is over stays over (the reviewer, #1176): one left in it can't write
// to it any more, nor does an fyi that reaches one still listening reopen it.
func TestH54WhatIsOverStaysOver(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"a note", "an fyi"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			_, notify := sink(t)
			a, b, c := claude("s-a", cli(t)), claude("s-b", cli(t)), claude("s-c", cli(t))
			for _, s := range [][]string{a, b, c} {
				r.as(t, s, "join")
			}
			r.say(t, a, "An app that waters plants.")
			r.say(t, b, "My view.")
			r.say(t, a, "We agree.", "--summary")
			r.as(t, b, "role", "implementer")
			if how == "a note" {
				r.refusedIn(t, c, "your discussion, on IDEA, is over; nothing written", "note", "--body", r.body(t, "late"))
			} else {
				r.gets(t, c, "peer-3")
				lock, err := wait.Listen(filepath.Join(r.dir, ".handoff"), "peer-3", "wait")
				if err != nil {
					t.Fatal(err)
				}
				out, err := r.atTerminalWith(t, notify, nil, "fyi", "Lunch.")
				lock.Close()
				if err != nil || !strings.Contains(out, "told implementer and peer-3 (") {
					t.Fatalf("fyi: %v\n%s", err, out)
				}
				if got := r.gets(t, c, "peer-3"); got != "#5 fyi - operator → peer-3: Lunch.\n" {
					t.Errorf("peer-3 was given:\n%s", got)
				}
			}
			want(t, "its inbox", r.as(t, c, "inbox"), "The discussion on IDEA is over.")
			want(t, "the next idea", r.as(t, claude("s-d", cli(t)), "join"), "on IDEA-2.\n", "No one else has joined yet. Nothing has been said.")
		})
	}
}

// What comes after a summary doesn't undo it (reviewer-2, #1177): not the
// operator's fyi, nor a note that crossed it. The one who summed up isn't
// woken again for the fyi, and once those who wrote have roles it is over.
func TestH54ASummaryStands(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"fyi", "note"} {
		t.Run(last, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			a, b := claude("s-a", cli(t)), claude("s-b", cli(t))
			r.as(t, a, "join")
			r.as(t, b, "join")
			r.as(t, codex("s-silent"), "join")
			r.saidAgo(t, 30*time.Minute, "note", "IDEA", "peer-1", "peer-2", "peer-3")
			r.saidAgo(t, 29*time.Minute, "note", "IDEA", "peer-2", "peer-1", "peer-3")
			r.saidAgo(t, 20*time.Minute, "summary", "IDEA", "peer-1", "peer-2", "peer-3")
			if last == "note" {
				r.saidAgo(t, 20*time.Minute, "note", "IDEA", "peer-2", "peer-1", "peer-3")
			} else {
				r.saidAgo(t, 15*time.Minute, "fyi", "IDEA", "operator", "peer-1", "peer-2", "peer-3")
				r.gets(t, a, "peer-1")
				if got := r.gets(t, a, "peer-1"); got != "" {
					t.Errorf("woken for the fyi after its summary:\n%s", got)
				}
				want(t, "handoff", r.h(t, "").out, "peer-1 summed up: handoff show 3")
			}
			r.as(t, a, "role", "reviewer")
			r.as(t, b, "role", "implementer")
			want(t, "the next idea", r.as(t, claude("s-c", cli(t)), "join"), "as peer-4, on IDEA-2.\n")
		})
	}
}

// A peer listens for itself alone, as the spare does: it takes no work sent to
// a role (reviewer-2, #1177). Nor does a wait its session began before it
// joined. No one is a peer by --as or HANDOFF_ROLE.
func TestH54APeerListensForItselfAlone(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	a := claude("s-a", cli(t))
	w := exec.Command(bin, "wait", "--for", "reviewer", "--timeout", "15s")
	w.Dir, w.Env = r.dir, env(a...)
	var out bytes.Buffer
	w.Stdout, w.Stderr = &out, &out
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.dir, ".handoff")
	for end := time.Now().Add(20 * time.Second); !wait.Listening(dir, "reviewer"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the wait never listened")
		}
	}
	r.as(t, a, "join")
	w.Wait()
	id := r.request(t, "W1", r.commitA)
	if strings.Contains(out.String(), id) {
		t.Errorf("a wait from before it joined took the reviewer's work:\n%s", out.String())
	}
	r.refusedIn(t, a, "listens only for itself, not for reviewer", "wait", "--for", "reviewer", "--timeout", "1s")
	if cur, _ := wait.ReadCursor(dir, "reviewer"); cur != 0 {
		t.Errorf("the reviewer's cursor moved to %d", cur)
	}
	for _, args := range [][]string{{"note", "--as", "peer-1", "--body", r.body(t, "b")}, {"inbox", "--as", "peer-1"}, {"inbox", "--as", "peer-1", "--for", "implementer"}} {
		r.refusedIn(t, a, "leave out --as and HANDOFF_ROLE", args...)
	}
	r.refused(t, "peer-1", "leave out --as and HANDOFF_ROLE", "inbox", "--for", "implementer")
}

// Nothing of one discussion reaches the next: one who goes on to another has
// a new name there, so a note of its held since the last is refused, and what
// it wasn't given of the last stays there (the reviewer, #1176).
func TestH54NothingGoesFromOneDiscussionToTheNext(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	a, b, c, d := claude("s-a", cli(t)), claude("s-b", cli(t)), claude("s-c", cli(t)), claude("s-d", cli(t))
	for _, s := range [][]string{a, b, c} {
		r.as(t, s, "join")
	}
	r.say(t, a, "An app that waters plants.")
	r.say(t, b, "My view.")
	p, pause := pauseAt(t, "write")
	held := make(chan result, 1)
	body := r.body(t, "meant for the first idea")
	go func() { held <- r.run(t, "", "", append(slices.Clone(c), pause), "note", "--body", body) }()
	p.reached(t)
	r.say(t, a, "We agree.", "--summary")
	r.as(t, b, "role", "implementer")
	want(t, "the next", r.as(t, d, "join"), "as peer-4, on IDEA-2.\n")
	want(t, "going on to it", r.as(t, c, "join"), "You are in the discussion in ", "as peer-5, on IDEA-2.\n", "peer-4 is in it too.")
	want(t, "joining again", r.as(t, c, "join"), "You are in the discussion already in ", "as peer-5, on IDEA-2.\n")
	p.release(t)
	if res := <-held; res.code != 2 || !strings.Contains(res.err, "nothing written") {
		t.Errorf("the held note: exit %d\n%s%s", res.code, res.out, res.err)
	}
	if got := r.gets(t, c, "peer-5"); got != "" {
		t.Errorf("given in the next discussion:\n%s", got)
	}
	want(t, "the next's first note", r.say(t, d, "A kite."), " → peer-5\n", "You wrote first, so you sum up.")
}

// With two in it, the one left when the other closes is woken to sum up; and
// one that closes once woken leaves that to the next (the reviewer, #1176).
func TestH54TheOneLeftSumsUp(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	pid, end := cliEnds(t)
	a, b := claude("s-a", pid), claude("s-b", cli(t))
	r.as(t, a, "join")
	r.as(t, b, "join")
	r.saidAgo(t, 20*time.Minute, "note", "IDEA", "peer-1", "peer-2")
	r.saidAgo(t, 15*time.Minute, "note", "IDEA", "peer-2", "peer-1")
	r.gets(t, a, "peer-1")
	r.gets(t, b, "peer-2")
	want(t, "the host's wake", r.gets(t, a, "peer-1"), "Sum up now with what there is.")
	end()
	want(t, "the wake of the one left", r.gets(t, b, "peer-2"), "Written so far: peer-2 1. Sum up now with what there is.")
	if got := r.gets(t, b, "peer-2"); got != "" {
		t.Errorf("woken twice for one silence:\n%s", got)
	}
	want(t, "its summary", r.say(t, b, "We agree.", "--summary"), "no one else is in the discussion now")
}

// A peer keeps its place through /clear, and its brief says where it stands.
func TestH54APeerKeepsItsPlaceThroughClear(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	pid := cli(t)
	a, b := claude("s-a", pid), claude("s-b", cli(t))
	r.as(t, a, "join")
	r.as(t, b, "join")
	r.say(t, b, "An app that waters plants.", "--title", "Idea")
	next := claude("s-a2", pid)
	out := r.run(t, "", hookIn("s-a2", "SessionStart", "clear"), next, "hook", "brief").out
	want(t, "the brief after /clear", out, "you are peer-1 in ", "When your turn ends, a hook listens for peer-1", "  #1 note peer-2: Idea\n")
	want(t, "its note", r.say(t, next, "My view."), " note IDEA → peer-2\n")
	// It had a role once, so it can't be the spare (H35).
	r.refusedIn(t, next, "this session has been peer-1 in ", "role", "spare")
}

// A session that lost its role joins on the operator's word, as it would take
// a role. One whose host process went, as a Codex server may, is still in its
// discussion when it runs a command; one whose own process ended isn't, and
// its process id is dropped, so another process given it isn't taken for it.
func TestH54WhoIsStillThere(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	pid, end := cliEnds(t)
	a, b, c := claude("s-a", cli(t)), codex("s-b"), claude("s-c", pid)
	r.as(t, a, "role", "reviewer")
	r.as(t, claude("s-r", cli(t)), "role", "reviewer")
	want(t, "one that lost its role", r.as(t, a, "join"), "as peer-1, on IDEA.\n")
	r.as(t, b, "join")
	r.as(t, c, "join")
	r.hostEnded(t, "s-b")
	want(t, "a note once its host went", r.say(t, b, "hello"), " → peer-1 and peer-3\n")
	end()
	r.as(t, claude("s-d", cli(t)), "join")
	if b := r.readBinding(t, "s-c"); b.Role != "peer-3" || !b.Gone || b.PID != 0 {
		t.Errorf("a closed one's binding: %+v", b)
	}
}

// hostEnded has the session id's binding name a host process that has ended,
// as a Codex server may before the session it ran does.
func (r *repo) hostEnded(t *testing.T, id string) {
	t.Helper()
	host, ends := cliEnds(t)
	b := r.readBinding(t, id)
	b.Host = host
	data, _ := json.Marshal(b)
	if err := os.WriteFile(filepath.Join(r.dir, ".handoff", "sessions", id+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	ends()
}

// One that writes is still there for the others too, though the process that
// hosted it has ended: they can answer it, and it sums up. When the one that
// wrote has closed, the last one left can't answer, so it and the operator are
// told what can be done (the reviewer, #1182).
func TestH54OneThatWritesIsThereForTheOthers(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	a, b := codex("s-a"), codex("s-b")
	r.as(t, a, "join")
	r.as(t, b, "join")
	r.hostEnded(t, "s-a")
	want(t, "the idea", r.say(t, a, "An app that waters plants."), " → peer-2\n", "You wrote first, so you sum up.")
	want(t, "handoff", r.h(t, "").out, "peer-1 and peer-2; peer-1 sums up. Written so far: peer-1 1, peer-2 none\n")
	want(t, "the answer", r.say(t, b, "My view."), " → peer-1\n", "peer-1 sums up.")

	r = newRepo(t)
	pid, end := cliEnds(t)
	a = claude("s-a", pid)
	r.as(t, a, "join")
	r.as(t, b, "join")
	r.say(t, a, "An app that waters plants.")
	end()
	want(t, "handoff, with one left", r.h(t, "").out, "peer-2; whoever wrote has closed. Ask a new session to join the discussion, or tell peer-2 to sum up\n")
	r.refusedIn(t, b, "they can ask a new session to join, or you to sum up with what there is: note --summary", "note", "--body", r.body(t, "My view."))
	want(t, "summing up alone", r.say(t, b, "One view, mine.", "--summary"), "posted #2 summary IDEA → no one")
}

// Whatever a session runs first once the process that hosted it has ended says
// it is there, such as the wait its brief names, or a show (the reviewer,
// #1188). Another's command says nothing of it, nor does its own bring back a
// role it lost.
func TestH54AnyCommandSaysTheSessionIsThere(t *testing.T) {
	t.Parallel()
	for _, first := range [][]string{{"wait", "--for", "peer-1", "--timeout", "1s"}, {"wait", "--timeout", "1s"}, {"inbox", "--for", "peer-1"}, {"show", "1"}, {"log", "IDEA"}} {
		t.Run(strings.Join(first, " "), func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			a, b := antigravity("s-a"), codex("s-b")
			r.as(t, a, "join")
			r.as(t, b, "join")
			r.say(t, b, "An app that waters plants.")
			r.hostEnded(t, "s-a")
			r.refusedIn(t, b, "no session is peer-1 in a discussion now", "wait", "--for", "peer-1", "--timeout", "1s")
			gen := r.readBinding(t, "s-a").Gen
			want(t, "the first command", r.as(t, a, first...), "#1 ")
			want(t, "a note to it after", r.say(t, b, "My view."), " → peer-1\n")
			if got := r.readBinding(t, "s-a"); got.Role != "peer-1" || got.Gen != gen {
				t.Errorf("its binding: %+v; want peer-1 at generation %d", got, gen)
			}
		})
	}
	t.Run("lost", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		a := codex("s-a")
		r.as(t, a, "role", "reviewer")
		r.as(t, codex("s-b"), "role", "reviewer")
		r.hostEnded(t, "s-a")
		was := r.readBinding(t, "s-a")
		r.run(t, "", "", a, "inbox", "--for", "reviewer")
		if got := r.readBinding(t, "s-a"); got.Role != "" || got.Lost == nil || got.Host != was.Host {
			t.Errorf("one that lost its role: %+v; was %+v", got, was)
		}
	})
}

// The pop-up's helper, which a hook starts with its own environment, says
// nothing of the session that names: the hook is for the one on its stdin, and
// the other may have closed (the reviewer, #1194).
func TestH54APopUpSaysNothingOfASession(t *testing.T) {
	t.Parallel()
	for _, as := range [][2][]string{{{"role", "reviewer-2"}, {"role", "reviewer"}}, {{"join"}, {"join"}}} {
		t.Run(as[0][0], func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			r.approved(t, "W1")
			old, active := codex("s-old"), codex("s-active")
			r.as(t, old, as[0]...)
			r.as(t, active, as[1]...)
			r.hostEnded(t, "s-old")
			was := r.readBinding(t, "s-old")
			al := r.decideAlert(t) // the decision is due again
			popups := filepath.Join(t.TempDir(), "popups")
			if err := os.WriteFile(popups+".release", nil, 0o644); err != nil {
				t.Fatal(err)
			}
			r.run(t, "", hookIn("s-active", "Stop"), append(slices.Clone(old), "HANDOFF_TEST_POPUP="+popups), "hook", "listen", "--timeout", "1s")
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				if data, _ := os.ReadFile(popups); len(data) > 0 && r.marked(al.Key) {
					break // the helper has opened the record, asked and ended
				}
				if time.Now().After(end) {
					t.Fatal("no pop-up, or it never ended")
				}
			}
			if got := r.readBinding(t, "s-old"); got.Host != was.Host || got.Gone != was.Gone {
				t.Errorf("the closed session's binding: %+v; was %+v", got, was)
			}
			if got := r.readBinding(t, "s-active"); !got.running() {
				t.Errorf("the hook's own session isn't running: %+v", got)
			}
		})
	}
}

// A discussion over when the next one began stays over, whoever comes back to
// it, and after the next one has ended too (the reviewer, #1182).
func TestH54AnOldDiscussionNeverComesBack(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	pa, endA := cliEnds(t)
	pb, endB := cliEnds(t)
	a, b, c, d := claude("s-a", pa), claude("s-b", pb), claude("s-c", cli(t)), claude("s-d", cli(t))
	r.as(t, a, "join")
	r.as(t, b, "join")
	r.say(t, a, "An app that waters plants.")
	r.say(t, b, "My view.")
	r.say(t, a, "We agree.", "--summary")
	endA()
	endB()
	want(t, "the next", r.as(t, c, "join"), "as peer-3, on IDEA-2.\n")
	r.as(t, d, "join")
	a, b = claude("s-a", cli(t)), claude("s-b", cli(t))
	back := func(when string) {
		t.Helper()
		want(t, when+", its start", r.run(t, "", hookIn("s-a", "SessionStart", "resume"), a, "hook", "brief").out, "The discussion on IDEA is over.")
		want(t, when+", the other's inbox", r.as(t, b, "inbox"), "The discussion on IDEA is over.")
		r.refusedIn(t, a, "your discussion, on IDEA, is over; nothing written", "note", "--body", r.body(t, "late, "+when))
	}
	back("with the next going on")
	r.say(t, c, "A kite.")
	r.say(t, d, "My view of the kite.")
	r.say(t, c, "We agree on the kite.", "--summary")
	r.as(t, c, "role", "implementer")
	r.as(t, d, "role", "reviewer")
	back("once the next has ended")
	if out := r.h(t, "").out; strings.Contains(out, "in discussion") {
		t.Errorf("handoff shows a discussion:\n%s", out)
	}
	want(t, "the third", r.as(t, codex("s-e"), "join"), "as peer-5, on IDEA-3.\n", "No one else has joined yet.")
}

// One who closed before the summary doesn't end the discussion with it: until
// one who wrote has a role, or all of them have closed, the operator sees who
// summed up, and can have them go on (reviewer-2, #1183).
func TestH54ASummaryAloneEndsNothing(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	pa, endA := cliEnds(t)
	pb, endB := cliEnds(t)
	a, b, c := claude("s-a", pa), claude("s-b", pb), claude("s-c", cli(t))
	for _, s := range [][]string{a, b, c, codex("s-silent")} {
		r.as(t, s, "join")
	}
	r.say(t, a, "An app that waters plants.")
	r.say(t, b, "My view.")
	endB()
	r.say(t, c, "Mine.")
	r.say(t, a, "We agree.", "--summary")
	want(t, "handoff", r.h(t, "").out, "in discussion, on IDEA:\n  peer-1, peer-3 and peer-4; peer-1 summed up: handoff show 4\n")
	endA()
	want(t, "more, once the one who summed up closed", r.say(t, c, "One thing more."), "posted #5 note IDEA → peer-4\n")
	want(t, "a late joiner", r.as(t, codex("s-d"), "join"), "as peer-5, on IDEA.\n", "#4 summary peer-1: We agree.")
	r.as(t, c, "role", "implementer")
	want(t, "the next idea", r.as(t, codex("s-e"), "join"), "as peer-6, on IDEA-2.\n")
}

// A write its session began as a role by --as, with none given, doesn't land
// once the session has joined a discussion, or been given another role (the
// reviewer, #1182).
func TestH54AWriteAsARoleDoesNotOutlastIt(t *testing.T) {
	t.Parallel()
	for _, then := range [][]string{{"join"}, {"role", "implementer"}, {"role", "reviewer"}} {
		t.Run(strings.Join(then, " "), func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			x := codex("s-x")
			id := r.request(t, "W1", r.commitA)
			pipe := filepath.Join(t.TempDir(), "body")
			if err := syscall.Mkfifo(pipe, 0o600); err != nil {
				t.Fatal(err)
			}
			done := make(chan result, 1)
			go func() {
				done <- r.run(t, "", "", x, "reply", "--as", "reviewer", "--verdict", "APPROVE", "--commit", r.commitA, "--body", pipe, id)
			}()
			// It opens once the command, its role resolved, reads the body.
			f, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0)
			for end := time.Now().Add(20 * time.Second); err != nil; f, err = os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0) {
				if len(done) > 0 || time.Now().After(end) {
					t.Fatalf("the reply never read its body: %v", err)
				}
				time.Sleep(5 * time.Millisecond)
			}
			r.as(t, x, then...)
			f.WriteString("Looks right.\n")
			f.Close()
			res := <-done
			if same := then[len(then)-1] == "reviewer"; same != (res.code == 0) {
				t.Errorf("the held reply: exit %d\n%s%s", res.code, res.out, res.err)
			} else if !same {
				want(t, "the refusal", res.err, "nothing written")
			}
		})
	}
}

// A session with no role is told what to do when asked to join.
func TestH54ASessionWithNoRoleIsToldOfJoin(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	out := r.run(t, "", hookIn("s-new", "SessionStart"), claude("s-new", cli(t)), "hook", "brief").out
	want(t, "the start", out, "If the operator asks you to join the discussion, run `", " join`. Until then, leave handoff alone.")
}
