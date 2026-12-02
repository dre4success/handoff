package wait

import (
	"testing"
	"time"
)

// Row 120: presence records the session a listener listens for, and when it
// let the lock go, to the clock's full precision, written before the lock
// goes.
func TestPresenceRecordsTheSessionAndTheEnd(t *testing.T) {
	dir := t.TempDir()
	f, err := ListenFor(dir, "reviewer", "wait", "ag-1")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := ReadPresence(dir, "reviewer"); err != nil || p.Session != "ag-1" || !p.Ended.IsZero() {
		t.Fatalf("while it listens: %+v %v", p, err)
	}
	before := time.Now()
	Release(f, dir, "reviewer")
	p, err := ReadPresence(dir, "reviewer")
	if err != nil || p.Session != "ag-1" || p.Ended.Before(before.Add(-time.Millisecond)) || p.Ended.After(time.Now()) {
		t.Fatalf("after it let go: %+v %v, released after %v", p, err, before)
	}
	if Listening(dir, "reviewer") {
		t.Fatal("still locked")
	}
	f, err = Listen(dir, "reviewer", "hook")
	if err != nil {
		t.Fatal(err)
	}
	Release(f, dir, "reviewer")
	if p, err := ReadPresence(dir, "reviewer"); err != nil || p.Session != "" || p.Ended.IsZero() {
		t.Fatalf("a listener with no session: %+v %v", p, err)
	}
}
