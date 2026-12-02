package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dre4success/handoff/internal/wait"
)

// H39 (row 120): an Antigravity session runs its wait as a daemon, so its
// Stop says fullyIdle true while the wait listens. The hook stands aside at
// once. Were it to try for the lock, as listen does for six seconds, it could
// take it from a wait that just delivered, and hold the turn with the wait's
// message behind it (evidence/h34/agy-probe/findings.md, finding 3).
func TestH39TheHookStandsAsideAtOnceForTheAgentsWait(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	agy := antigravity("ag-1")
	r.as(t, agy, "role", "reviewer")
	w := exec.Command(bin, "wait", "--for", "reviewer", "--timeout", "30s")
	w.Dir, w.Env = r.dir, env(agy...)
	var wout bytes.Buffer
	w.Stdout = &wout
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Process.Kill(); w.Wait() })
	r.listenedForSession(t, "reviewer", "ag-1")

	// The Stop of the turn that started the wait, fully idle; a note lands
	// while the hook is still starting, and the wait delivers it.
	hook := exec.Command(bin, "hook", "listen", "--timeout", "10s")
	hook.Dir, hook.Env = t.TempDir(), env(agy...)
	hook.Stdin = strings.NewReader(agyStopIdle("ag-1", r.dir, 0, true))
	var hout, herr bytes.Buffer
	hook.Stdout, hook.Stderr = &hout, &herr
	began := time.Now()
	if err := hook.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- hook.Wait() }()
	time.Sleep(time.Second)
	r.ok(t, "implementer", "note", "--to", "reviewer", "--item", "W1", "--body", r.body(t, "read this"))
	if err := w.Wait(); err != nil || !strings.Contains(wout.String(), "note W1 implementer → reviewer") {
		t.Fatalf("the agent's wait: %v %q", err, wout.String())
	}
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		hook.Process.Kill()
		<-done
		t.Fatalf("the hook held the turn after the agent's wait delivered: %q %q", hout.String(), herr.String())
	}
	if strings.TrimSpace(hout.String()) != "{}" || time.Since(began) > 8*time.Second {
		t.Fatalf("the hook didn't stand aside: %q %q after %v", hout.String(), herr.String(), time.Since(began))
	}
	if wait.Listening(filepath.Join(r.dir, ".handoff"), "reviewer") {
		t.Fatal("the hook took the role's lock")
	}
}

// The reviewer's #934, 1, and reviewer-2's #935: a listener of another
// session is no reason to stand aside, be it a wait or a hook. The role moves
// to an Antigravity session while the old session's listener still holds the
// lock; the new session's Stop, fully idle with no wait of its own, tries for
// the lock as before, takes over once the old listener lets it go, and wakes
// the agent with what waits.
func TestH39TheHookTakesOverFromAnotherSessionsListener(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"a wait": {"wait", "--for", "reviewer", "--timeout", "30s"},
		"a hook": {"hook", "listen", "--timeout", "30s"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			old := claude("s-old", cli(t))
			r.as(t, old, "role", "reviewer")
			p, pause := pauseAt(t, "deliver")
			l := exec.Command(bin, args...)
			l.Dir, l.Env, l.Stdin = r.dir, env(append(old, pause)...), strings.NewReader(hookIn("s-old", "Stop"))
			var lout, lerr bytes.Buffer
			l.Stdout, l.Stderr = &lout, &lerr
			if err := l.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { l.Process.Kill(); l.Wait() })
			r.listenedForSession(t, "reviewer", "s-old")
			note := idOf(t, r.run(t, "implementer", "", nil, "note", "--to", "reviewer", "--item", "W1", "--body", r.body(t, "for the new holder")).out)
			p.reached(t) // the old listener holds the lock, its delivery held
			agy := antigravity("ag-1")
			r.as(t, agy, "role", "reviewer")
			hook := exec.Command(bin, "hook", "listen", "--timeout", "10s")
			hook.Dir, hook.Env = t.TempDir(), env(agy...)
			hook.Stdin = strings.NewReader(agyStopIdle("ag-1", r.dir, 0, true))
			var hout, herr bytes.Buffer
			hook.Stdout, hook.Stderr = &hout, &herr
			if err := hook.Start(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(750 * time.Millisecond)
			p.release(t) // the old listener finds the role moved, and lets the lock go
			if l.Wait(); strings.Contains(lout.String()+lerr.String(), "#"+note+" note") {
				t.Fatalf("the old listener delivered: %q %q", lout.String(), lerr.String())
			}
			if err := hook.Wait(); err != nil {
				t.Fatalf("the hook: %v %q", err, herr.String())
			}
			var o struct{ Decision, Reason string }
			if json.Unmarshal(hout.Bytes(), &o) != nil || !strings.Contains(o.Reason, "#"+note+" note W1 implementer → reviewer") {
				t.Fatalf("the new holder's hook didn't take over: %q %q", hout.String(), herr.String())
			}
		})
	}
}

// The reviewer's #934, 2, and #940: the session's own wait ends just before
// its Stop hook looks, having delivered or timed out. Its message waits to
// reach the agent until the hook lets the turn go, and with it the agent's
// cue to start its next wait, so the hook stands aside rather than take the
// free lock and hold the turn. Once that moment has passed, a Stop with no
// wait running listens, as the safety net.
func TestH39TheHookStandsAsideJustAfterItsOwnWaitEnds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		timeout string
		code    int
		note    bool
	}{
		"delivered": {"30s", 0, true},
		"timed out": {"1s", 3, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			agy := antigravity("ag-1")
			r.as(t, agy, "role", "reviewer")
			w := exec.Command(bin, "wait", "--for", "reviewer", "--timeout", c.timeout)
			w.Dir, w.Env = r.dir, env(agy...)
			var wout bytes.Buffer
			w.Stdout = &wout
			if err := w.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { w.Process.Kill(); w.Wait() })
			r.listenedForSession(t, "reviewer", "ag-1")
			if c.note {
				r.ok(t, "implementer", "note", "--to", "reviewer", "--item", "W1", "--body", r.body(t, "read this"))
			}
			if err := w.Wait(); exitCode(err) != c.code || c.note != strings.Contains(wout.String(), "note W1 implementer → reviewer") {
				t.Fatalf("the agent's wait: %v %q", err, wout.String())
			}
			began := time.Now()
			aside := runAt(t, t.TempDir(), agyStopIdle("ag-1", r.dir, 0, true), agy, "hook", "listen", "--timeout", "5s")
			if strings.TrimSpace(aside.out) != "{}" || time.Since(began) > 4*time.Second {
				t.Fatalf("the hook held the turn with its own wait's message behind it: %q %q after %v", aside.out, aside.err, time.Since(began))
			}
			time.Sleep(ownEndGrace + 500*time.Millisecond)
			if net := runAt(t, t.TempDir(), agyStopIdle("ag-1", r.dir, 0, true), agy, "hook", "listen", "--timeout", "1s"); !strings.Contains(net.out, "nothing new for reviewer") {
				t.Fatalf("with no wait running, later: %q %q", net.out, net.err)
			}
		})
	}
}

// listenedForSession waits until role's presence names session's listener,
// still listening: a listener takes the lock before it writes its presence
// (reviewer-2, #935).
func (r *repo) listenedForSession(t *testing.T, role, session string) {
	t.Helper()
	dir := filepath.Join(r.dir, ".handoff")
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if p, err := wait.ReadPresence(dir, role); err == nil && p.Session == session && p.Ended.IsZero() && wait.Listening(dir, role) {
			return
		}
	}
	t.Fatalf("no listener of %s for %s after 30 s", session, role)
}
