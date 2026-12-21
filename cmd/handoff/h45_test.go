package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dre4success/handoff/internal/wait"
)

// H45 (row 125): the operator's latest word. An fyi is given whole; inbox
// shows what the operator sent since; other commands remind of it.

const (
	notGiven = "\nfrom the operator, not given to you yet:\n"
	sentThis = "handoff: the operator sent you this, not given to you yet; read each with `"
	tooLate  = "  What you just wrote is already in the record. If this changes it, say so with a note.\n"
)

// fyi sends an fyi from the operator's terminal.
func (r *repo) fyi(t *testing.T, words string) {
	t.Helper()
	if out, err := r.atTerminal(t, "", nil, "fyi", words); err != nil {
		t.Fatalf("fyi: %v\n%s", err, out)
	}
}

// What the field notes tell of: an fyi wakes a session, the operator corrects
// it while the session's turn goes on, and the session is about to act.
func TestH45ACorrectionShowsBeforeTheSessionActs(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	s := claude("s-rev", cli(t))
	r.as(t, s, "role", "reviewer")
	listen := func() result {
		t.Helper()
		return r.run(t, "", hookIn("s-rev", "Stop"), s, "hook", "listen", "--timeout", "1s")
	}
	cursor := func() int64 {
		t.Helper()
		c, err := wait.ReadCursor(filepath.Join(r.dir, ".handoff"), "reviewer")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	wrong := "Build it out and install it, on the device that is connected, and tell the others to do the same with theirs."
	r.fyi(t, wrong)
	res := listen()
	if res.code != exitWake || !strings.Contains(res.err, "#1 fyi - operator → reviewer: "+wrong+"\nThat is all of it: act on it as your brief says. Listening starts again") {
		t.Fatalf("the fyi, whole: exit %d\n%s", res.code, res.err)
	}
	if out := r.as(t, s, "inbox"); strings.Contains(out, notGiven) {
		t.Fatalf("inbox, with nothing new from the operator:\n%s", out)
	}
	r.fyi(t, "Sorry, wrong message.\nDisregard it.")
	at := cursor()

	// The look before acting: whole, in inbox and in the brief.
	want := notGiven + "  #2 fyi - operator → reviewer:\n      Sorry, wrong message.\n      Disregard it.\n"
	for _, cmd := range []string{"inbox", "brief"} {
		if out := r.as(t, s, cmd); !strings.Contains(out, want) {
			t.Fatalf("%s lacks the correction:\n%s", cmd, out)
		}
	}
	if q := r.run(t, "", "", s, "inbox", "--quiet"); q.code != 0 || q.out+q.err != "" {
		t.Fatalf("inbox --quiet: exit %d, %q", q.code, q.out+q.err)
	}

	// A command that writes isn't refused; it says what it came before.
	line := "  #2 fyi - operator → reviewer: Sorry, wrong message. […]\n"
	w := r.run(t, "", "", s, "note", "--item", "W1", "--to", "implementer", "--body", r.body(t, "passing it on"))
	if w.code != 0 || !strings.Contains(w.out, "posted #3 note W1") || !strings.Contains(w.err, sentThis) || !strings.HasSuffix(w.err, line+tooLate) {
		t.Fatalf("note: exit %d\n%s%s", w.code, w.out, w.err)
	}
	// One that only reads, or was refused, wrote nothing to take back.
	for _, args := range [][]string{{"show", "1"}, {"log", "W1"}, {"claim", "99"}} {
		if g := r.run(t, "", "", s, args...); !strings.Contains(g.err, line) || strings.Contains(g.err, tooLate) || strings.Contains(g.out, "Sorry") {
			t.Fatalf("%v: exit %d\n%s%s", args, g.code, g.out, g.err)
		}
	}

	// show of the entry itself needs no reminder of it.
	if g := r.run(t, "", "", s, "show", "2"); g.code != 0 || g.err != "" {
		t.Fatalf("show 2: exit %d\n%s", g.code, g.err)
	}

	// None of it took the fyi from the listener.
	if c := cursor(); c != at {
		t.Fatalf("the cursor moved from #%d to #%d", at, c)
	}
	if res := listen(); res.code != exitWake || !strings.Contains(res.err, "#2 fyi - operator → reviewer:\n    Sorry, wrong message.\n    Disregard it.\nThat is all of it") {
		t.Fatalf("the correction, delivered: exit %d\n%s", res.code, res.err)
	}
	if g := r.run(t, "", "", s, "show", "1"); g.err != "" {
		t.Fatalf("show, once it was given:\n%s", g.err)
	}
}

// Only the session the operator's word is for sees it: not a session given
// the role later, another role, or whoever looks at that role's inbox.
func TestH45OnlyItsOwnSessionSeesIt(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	impl, old := claude("s-impl", cli(t)), claude("s-old", cli(t))
	r.as(t, impl, "role", "implementer")
	r.as(t, old, "role", "reviewer")
	r.fyi(t, "Carry on.")
	if out := r.as(t, old, "inbox"); !strings.Contains(out, notGiven+"  #2 fyi - operator → reviewer: Carry on.\n") || strings.Contains(out, "→ implementer") {
		t.Fatalf("the reviewer's inbox:\n%s", out)
	}
	if out := r.as(t, impl, "inbox", "--for", "reviewer"); strings.Contains(out, notGiven) {
		t.Fatalf("the reviewer's inbox, as the implementer sees it:\n%s", out)
	}
	if res := r.run(t, "", "", nil, "inbox", "--for", "reviewer"); strings.Contains(res.out, notGiven) || res.err != "" {
		t.Fatalf("the reviewer's inbox, at the operator's terminal:\n%s%s", res.out, res.err)
	}
	if res := r.run(t, "", "", nil, "show", "1"); res.err != "" {
		t.Fatalf("show, at the operator's terminal: %s", res.err)
	}
	nu := claude("s-new", cli(t))
	r.as(t, nu, "role", "reviewer")
	if out := r.as(t, nu, "inbox"); strings.Contains(out, notGiven) {
		t.Fatalf("a session given the role since:\n%s", out)
	}
}

// A decision counts as the operator's word, such as a hold on work about to
// be merged; and only the newest few show.
func TestH45ADecisionAndTheNewestFew(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	req := r.decided(t, "W1", r.commitA)
	r.deny(t, nil, req)
	if out := r.ok(t, "implementer", "inbox"); !strings.Contains(out, notGiven+"  #3 decision W1 operator → implementer: approve #1\n  #4 decision W1 operator → implementer: deny #1\n") {
		t.Fatalf("a hold:\n%s", out)
	}
	for _, item := range []string{"W2", "W3", "W4", "W5"} {
		r.decided(t, item, r.commitB)
	}
	// The older one is still in reach, by its id (the reviewer, #1012).
	out := r.ok(t, "implementer", "inbox")
	_, list, _ := strings.Cut(out, notGiven)
	list, _, _ = strings.Cut(list, "\n\n")
	if !strings.HasPrefix(list, "  1 older, to read with `") || !strings.Contains(list, " show <id>`: #3\n  #4 ") || strings.Count(list, "decision") != wordLimit {
		t.Fatalf("six from the operator:\n%s", out)
	}
	if res := r.h(t, "implementer", "log", "W1"); !strings.Contains(res.err, "\n  1 older: `") || !strings.Contains(res.err, " inbox` lists them\n  #4 ") {
		t.Fatalf("the reminder of six:\n%s", res.err)
	}
}

// A wake with a whole fyi and a request names the request alone to read (the
// reviewer, #988).
func TestH45TheWakeSaysWhichToRead(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	s := claude("s-rev", cli(t))
	r.as(t, s, "role", "reviewer")
	r.fyi(t, "First, #7 matters.\n#8 doesn't.")
	r.request(t, "W1", r.commitA)
	res := r.run(t, "", hookIn("s-rev", "Stop"), s, "hook", "listen", "--timeout", "1s")
	if !strings.Contains(res.err, "\nRead #2 with `") || !strings.Contains(res.err, " show <id>`; any other fyi here is whole. Act on each as your brief says. Listening starts again") {
		t.Fatalf("an fyi and a request:\n%s", res.err)
	}
}

func TestH45ReadHint(t *testing.T) {
	const each, all = "Read each with `h show <id>` and act on it as your brief says.", "That is all of it: act on it as your brief says."
	for _, c := range []struct{ out, want string }{
		{"#1 request W1 a → b: t @ c\n#2 note - a → b: x\n", each},
		{"#1 fyi - operator → b: Carry on.\n", all},
		{"#1 fyi - operator → b (re #5):\n    One.\n    #9 two…\n  W1 is approved\n", all},
		{"#1 fyi - operator → b: cut…\n", each},
		{"#1 fyi - operator → b: cut… (re #5)\n", each},
		{"#1 fyi - operator → b: Hi.\n#2 reply W1 a → b: APPROVE on #1 @ c\n#3 fyi - operator → b: cut…\n", "Read #2 and #3 with `h show <id>`; any other fyi here is whole. Act on each as your brief says."},
	} {
		if got := readHint(c.out, "h"); got != c.want {
			t.Errorf("%q: %q, want %q", c.out, got, c.want)
		}
	}
}

// An fyi over the limit, with a short first line, never looks whole: not in
// the wake, nor in inbox (the reviewer and reviewer-2, #1012, #1013).
func TestH45ALongFyiSaysItIsCut(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	s := claude("s-rev", cli(t))
	r.as(t, s, "role", "reviewer")
	r.fyi(t, "First line.\n"+strings.Repeat("x", 2000)+"\nCritical correction.")
	r.fyi(t, "Carry on.")
	out := r.as(t, s, "inbox")
	if !strings.Contains(out, notGiven+"  #1 fyi - operator → reviewer: First line. xxx") || !strings.Contains(out, "x…\n  #2 fyi - operator → reviewer: Carry on.\n  Not all of #1 is here: read it with `") {
		t.Fatalf("inbox:\n%s", out)
	}
	res := r.run(t, "", hookIn("s-rev", "Stop"), s, "hook", "listen", "--timeout", "1s")
	if !strings.Contains(res.err, "x…\n#2 fyi") || !strings.Contains(res.err, "\nRead #1 with `") || strings.Contains(res.err, "That is all of it") {
		t.Fatalf("the wake:\n%s", res.err)
	}
}

// A hook's session is the one its stdin names: the brief shows that one's
// word, whatever its environment names, or if it names none (the reviewer
// and reviewer-2, #1012, #1013).
func TestH45TheBriefIsForTheHooksSession(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	old := []string{"CODEX_THREAD_ID=s-old"}
	r.as(t, old, "role", "reviewer")
	r.as(t, claude("s-impl", cli(t)), "role", "implementer")
	r.fyi(t, "Carry on.")
	mine := notGiven + "  #2 fyi - operator → reviewer: Carry on.\n"
	if n := len(r.snap(t).Entries); n != 2 {
		t.Fatalf("%d fyis, want 2", n)
	}
	brief := func(stdin string, env []string, args ...string) string {
		t.Helper()
		res := r.run(t, "", stdin, env, append([]string{"hook", "brief"}, args...)...)
		if res.code != 0 || !strings.Contains(res.out, "you are reviewer in ") {
			t.Fatalf("hook brief %v: exit %d\n%s%s", args, res.code, res.out, res.err)
		}
		return res.out
	}
	if out := brief(hookIn("s-new", "SessionStart"), old, "--as", "reviewer"); strings.Contains(out, notGiven) {
		t.Fatalf("another session's fyi, in the brief of the one on stdin:\n%s", out)
	}
	if out := brief(hookIn("s-old", "SessionStart"), nil); !strings.Contains(out, mine) {
		t.Fatalf("a session named only on stdin misses its fyi:\n%s", out)
	}
	// Antigravity takes the brief as JSON.
	if out := strings.ReplaceAll(brief(agyIn("s-old", "SessionStart", r.dir, 0), nil), `\n`, "\n"); !strings.Contains(out, mine) {
		t.Fatalf("a conversation named only on stdin misses its fyi:\n%s", out)
	}
}

// A cursor that can't be read never looks like nothing from the operator,
// and stays as it is (the reviewer, #1012).
func TestH45ACursorThatCantBeRead(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	s := claude("s-rev", cli(t))
	r.as(t, s, "role", "reviewer")
	r.fyi(t, "Carry on.")
	path := wait.CursorPath(filepath.Join(r.dir, ".handoff"), "reviewer")
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := r.as(t, s, "inbox"); !strings.Contains(out, "\nfrom the operator: can't tell whether there is anything not given to you yet: cursor for reviewer: ") {
		t.Fatalf("inbox:\n%s", out)
	}
	w := r.run(t, "", "", s, "note", "--item", "W1", "--to", "implementer", "--body", r.body(t, "x"))
	if w.code != 0 || !strings.Contains(w.out, "posted #2 note") || !strings.Contains(w.err, "handoff: can't tell whether the operator sent you anything not given to you yet: cursor for reviewer: ") {
		t.Fatalf("note: exit %d\n%s%s", w.code, w.out, w.err)
	}
	if q := r.run(t, "", "", s, "inbox", "--quiet"); q.code != 0 || q.out+q.err != "" {
		t.Fatalf("inbox --quiet: exit %d, %q", q.code, q.out+q.err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{broken" {
		t.Fatalf("the cursor was written over: %q", b)
	}
}

// Whose word shows follows who the caller may act as: its binding,
// HANDOFF_ROLE and --as, which must agree. --for is only a view (the
// reviewer, #1019). The inbox itself can still be read.
func TestH45OnlyTheRoleTheCallerActsAs(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	impl := claude("s-impl", cli(t))
	r.as(t, impl, "role", "implementer")
	r.ok(t, "operator", "note", "--item", "W1", "--to", "reviewer", "--title", "Update", "--body", r.body(t, "Pause this work."))
	const shows, hides, refused = "shows", "hides", "refused"
	for _, c := range []struct {
		env  string
		sess []string
		args []string
		want string
	}{
		{"", nil, []string{"--for", "reviewer"}, hides},
		{"", nil, []string{"--as", "reviewer"}, shows},
		{"", nil, []string{"--as", "reviewer", "--for", "reviewer"}, shows},
		{"", nil, []string{"--as", "implementer", "--for", "reviewer"}, hides},
		{"reviewer", nil, nil, shows},
		{"reviewer", nil, []string{"--for", "reviewer"}, shows},
		{"reviewer", nil, []string{"--as", "reviewer", "--for", "reviewer"}, shows},
		{"implementer", nil, []string{"--for", "reviewer"}, hides},
		{"implementer", nil, []string{"--as", "reviewer"}, refused},
		{"implementer", nil, []string{"--as", "reviewer", "--for", "reviewer"}, hides},
		{"", impl, []string{"--for", "reviewer"}, hides},
		{"", impl, []string{"--as", "reviewer", "--for", "reviewer"}, hides},
		{"reviewer", impl, []string{"--for", "reviewer"}, hides},
	} {
		for _, cmd := range []string{"inbox", "brief"} {
			res := r.run(t, c.env, "", c.sess, append([]string{cmd}, c.args...)...)
			got := hides
			switch {
			case res.code != 0:
				got = refused
			case strings.Contains(res.out, notGiven+"  #1 note W1 operator → reviewer: Update"):
				got = shows
			case strings.Contains(res.out, "Update"):
				got = "shown out of place"
			}
			if got != c.want {
				t.Errorf("HANDOFF_ROLE=%s, session %v, %s %v: %s, want %s\n%s%s", c.env, c.sess != nil, cmd, c.args, got, c.want, res.out, res.err)
			}
		}
	}
}

// A session given another role while its command runs isn't reminded of what
// was sent to the old one since: that is for the session that has it now (the
// reviewer, #1025). So too when the command's role came from --as alone.
func TestH45NoReminderForARoleThatMoved(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		bound   bool
		args    []string
		at      string
		refused bool
		id      string // of the operator's note
	}{
		{"bound before its write", true, nil, "write", true, "#1"},
		{"bound after its write", true, nil, "remind", false, "#2"},
		{"by --as alone", false, []string{"--as", "reviewer"}, "remind", false, "#2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			moves, next := claude("s-moves", cli(t)), claude("s-new", cli(t))
			if c.bound {
				r.as(t, moves, "role", "reviewer")
			}
			p, pause := pauseAt(t, c.at)
			cmd := exec.Command(bin, append([]string{"note", "--to", "implementer", "--item", "W1", "--body", r.body(t, "late")}, c.args...)...)
			cmd.Dir, cmd.Env = r.dir, env(append(moves, pause)...)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			p.reached(t)
			r.as(t, moves, "role", "reviewer-2")
			r.as(t, next, "role", "reviewer")
			r.ok(t, "operator", "note", "--item", "W1", "--to", "reviewer", "--body", r.body(t, "For new reviewer only."))
			p.release(t)
			if err := cmd.Wait(); (err != nil) != c.refused || c.refused && !strings.Contains(stderr.String(), "moved while this command ran") {
				t.Fatalf("the paused note: %v\n%s", err, stderr.String())
			}
			if strings.Contains(stderr.String(), "the operator sent you") {
				t.Errorf("reminded of the old role's word:\n%s", stderr.String())
			}
			if out := r.as(t, next, "inbox"); !strings.Contains(out, notGiven+"  "+c.id+" note W1 operator → reviewer: For new reviewer only.") {
				t.Errorf("the new reviewer's inbox:\n%s", out)
			}
		})
	}
}
