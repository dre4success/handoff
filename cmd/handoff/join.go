package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dre4success/handoff/internal/notify"
	"github.com/dre4success/handoff/internal/record"
	"github.com/dre4success/handoff/internal/status"
	"github.com/dre4success/handoff/internal/wait"
)

// A discussion (H54, row 143). The operator has an idea and hasn't chosen
// who builds it, so they tell each session "join the discussion", and tell
// any one of them the idea. A session that joins has no role: it gets a name,
// peer-1, peer-2 and so on, kept only in its binding and never in
// config.json, so nothing is left of it once the operator gives the session
// a role. A peer can only talk: what it writes with note is one entry that
// goes to every other peer of its discussion. It can ask for no review, give
// no verdict, and be asked for none.

// talk is a peer's place in a discussion, in its binding.
type talk struct {
	Item   string `json:"item"` // what its entries are on: IDEA, IDEA-2 …
	Joined string `json:"joined"`
	// Over says another discussion began since, so this one is over for good.
	Over bool `json:"over,omitempty"`
}

const (
	talkItem = "IDEA"
	// talkOver is how long after the last peer joined or wrote a discussion
	// is over, so the next to join starts a new one. A closed Codex or
	// Antigravity session can't be told from an open one, and would
	// otherwise keep an old discussion alive. A day, so that one begun in an
	// evening can go on the next morning.
	talkOver = 24 * time.Hour
	// talkQuiet is how long nothing is written before the one who sums up is
	// woken to do so with what there is: one that was told of the idea and
	// says nothing would otherwise hold the discussion up for good (the
	// reviewer, #1170).
	talkQuiet = 10 * time.Minute
	// summaryKind is the entry that sums a discussion up.
	summaryKind = "summary"
)

var peerName = regexp.MustCompile(`^peer-([1-9][0-9]{0,8})$`)

// isPeer says whether name is a peer's. A project whose config already lists
// a role of that name keeps it as that role, as with the spare.
func (a *app) isPeer(name string) bool {
	if !peerName.MatchString(name) {
		return false
	}
	_, listed := a.cfg.role(name)
	return !listed
}

func peerNumber(name string) int {
	m := peerName.FindStringSubmatch(name)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// peers is the peers whose sessions may still run, by number. The caller's
// does, whatever is known of its process.
func (a *app) peers() []binding {
	bs, _ := a.bindings()
	me := callerSession().ID
	bs = slices.DeleteFunc(bs, func(b binding) bool {
		return !a.isPeer(b.Role) || b.Talk == nil || !b.running() && b.Session != me
	})
	slices.SortFunc(bs, func(x, y binding) int { return cmp.Compare(peerNumber(x.Role), peerNumber(y.Role)) })
	return bs
}

// discussion is how a discussion stands.
type discussion struct {
	item string
	in   []string       // who is in it now, by number
	said []record.Entry // oldest first
	// host is who sums up: the first to have written of those still in it. So
	// it is whoever the operator told the idea, or, when they sent it with
	// fyi, the first to answer; never one that was closed before it wrote;
	// and when that one leaves, the next (reviewer-2, #1171).
	host string
}

// discussionOn reads the discussion on item, with the peers there are now.
// Only what peers wrote, and the operator's fyis to them, count: another's
// note on an item of the same name is no part of it.
func (a *app) discussionOn(item string, peers []binding, entries []record.Entry) *discussion {
	d := &discussion{item: item}
	for _, b := range peers {
		if b.Talk.Item == item {
			d.in = append(d.in, b.Role)
		}
	}
	for _, e := range entries {
		ours := a.isPeer(e.From) || e.From == status.Operator && e.Kind == "fyi"
		if e.Item != item || !ours {
			continue
		}
		d.said = append(d.said, e)
		if d.host == "" && slices.Contains(d.in, e.From) {
			d.host = e.From
		}
	}
	return d
}

// summedUp is the summary of the discussion as it stands, or nil: one with
// nothing said by a peer after it. The operator's fyi, such as thanks, doesn't
// undo it (reviewer-2, #1177).
func (d *discussion) summedUp() *record.Entry {
	for i := len(d.said) - 1; i >= 0; i-- {
		switch e := &d.said[i]; {
		case e.From == status.Operator:
		case e.Kind == summaryKind:
			return e
		default:
			return nil
		}
	}
	return nil
}

// written says how much each has written: "peer-1 2, peer-2 none".
func (d *discussion) written() string {
	var parts []string
	for _, p := range d.in {
		n := 0
		for _, s := range d.said {
			if s.From == p {
				n++
			}
		}
		parts = append(parts, p+" "+map[bool]string{true: "none", false: strconv.Itoa(n)}[n == 0])
	}
	return strings.Join(parts, ", ")
}

// silent is who in the discussion has written nothing.
func (d *discussion) silent() []string {
	return slices.DeleteFunc(slices.Clone(d.in), func(p string) bool {
		return slices.ContainsFunc(d.said, func(s record.Entry) bool { return s.From == p })
	})
}

// over says the discussion has had its end. Summed up, if before a note that
// crossed the summary, it ends once one who wrote has gone on, as to a role, or
// all who wrote have closed; else, once all who wrote have gone on. One that
// said nothing, and may be closed, would otherwise keep it going, and the next
// idea would land in it. One who closed doesn't end it while another who wrote
// is there, summed up or not: the operator may have more to ask (reviewer-2,
// #1183). held is the names sessions have, closed or not.
func (d *discussion) over(held []string) bool {
	var wrote, out, on int
	summed := false
	for _, s := range d.said {
		if s.From == status.Operator {
			continue
		}
		wrote++
		summed = summed || s.Kind == summaryKind
		if !slices.Contains(d.in, s.From) {
			out++
		}
		if !slices.Contains(held, s.From) {
			on++
		}
	}
	return wrote > 0 && (on == wrote || summed && (on > 0 || out == wrote))
}

// liveTalk is the item of the discussion going on, or "": of those the peers
// are in and not over, the one joined or written to last, if that was under
// talkOver ago. Only that one is joined, written to, woken for or given an
// fyi of its own, so what is over isn't reopened by what comes late (the
// reviewer, #1176).
func (a *app) liveTalk(peers []binding, entries []record.Entry) string {
	at := map[string]time.Time{}
	note := func(item, ts string) {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil && t.After(at[item]) {
			at[item] = t
		}
	}
	for _, b := range peers {
		if !b.Talk.Over {
			note(b.Talk.Item, b.Talk.Joined)
		}
	}
	var held []string
	bs, _ := a.bindings()
	for _, b := range bs {
		held = append(held, b.Role)
	}
	for item := range at {
		d := a.discussionOn(item, peers, entries)
		for _, s := range d.said {
			note(item, s.TS)
		}
		if d.over(held) {
			delete(at, item)
		}
	}
	live := ""
	for item, t := range at {
		if a.store.Now().Sub(t) < talkOver && (live == "" || t.After(at[live])) {
			live = item
		}
	}
	return live
}

// cmdJoin takes the calling session into the discussion, as a peer. The
// operator asks for it, in the session's chat, as they give a role.
func (a *app) cmdJoin(args []string) (int, error) {
	pos, err := parse(flag.NewFlagSet("join", flag.ContinueOnError), args)
	if err == nil {
		err = noArgs(pos)
	}
	if err == nil {
		err = a.open()
	}
	if err != nil {
		return 0, err
	}
	s := callerSession()
	if s.ID == "" {
		return 0, errors.New(`handoff join is for a Claude Code, Codex or Antigravity session: tell each session "join the discussion", and it runs it`)
	}
	if env := os.Getenv("HANDOFF_ROLE"); env != "" {
		return 0, fmt.Errorf("this session's settings fix its role to %s (HANDOFF_ROLE), and a discussion is for sessions with no role; refused", env)
	}
	b, fresh, err := a.join(s)
	if err != nil {
		return 0, err
	}
	already := ""
	if !fresh {
		already = " already"
	}
	fmt.Fprintf(a.stdout, "You are in the discussion%s in %s, as %s, on %s.\n\n", already, filepath.Base(filepath.Dir(a.dir)), b.Role, b.Talk.Item)
	a.warnOutside(a.stdout, s, "")
	if err := a.writeBrief(a.stdout, b.Role, listenMaybe); err != nil {
		return 0, err
	}
	fmt.Fprintf(a.stdout, "\nNow tell the operator that you've joined, as %s, and who else is in.\n", b.Role)
	return exitOK, nil
}

// join gives s a place in the discussion going on, or in a new one. It is
// decided and written under the locks of a role's move, so two sessions that
// join at once get two names and one discussion. A session with a role is
// refused, and nothing of it changes: a note to its role could reach another
// session given the role since (the reviewer, #1170).
func (a *app) join(s session) (b binding, fresh bool, err error) {
	unlock, err := a.lockRoles()
	if err != nil {
		return binding{}, false, err
	}
	defer unlock()
	snap, err := a.store.Current()
	if err != nil {
		return binding{}, false, err
	}
	bound, marked, err := a.sessionFiles()
	if err != nil {
		return binding{}, false, err
	}
	now := a.store.Now().UTC()
	item := a.liveTalk(a.peers(), snap.Entries)
	b, had := a.readBinding(s.ID)
	switch {
	case had && b.Role != "" && !a.isPeer(b.Role):
		return binding{}, false, fmt.Errorf("this session is %s in %s, and stays so; a discussion is for sessions with no role. Tell the operator: they can start a new session to join it", b.Role, filepath.Base(filepath.Dir(a.dir)))
	case had && b.Role != "" && item != "" && b.Talk != nil && b.Talk.Item == item:
		b.PID, b.Host, b.Gone = s.PID, s.Host, false // resumed since, perhaps
	default:
		// One who was in another discussion gets a new name too, and a new
		// generation: so what it was still writing there is refused, its
		// listener there stops, and what it wasn't given there isn't given
		// here (the reviewer, #1176).
		if fresh = true; item == "" {
			item = a.nextTalk(snap, append(bound, marked...))
		}
		b = binding{V: 1, Role: a.nextPeer(snap, append(bound, marked...)), Session: s.ID, PID: s.PID, Host: s.Host,
			Since: now.Format(time.RFC3339Nano), Gen: now.UnixNano(), CLI: a.cli(), Talk: &talk{Item: item, Joined: now.Format(time.RFC3339Nano)}}
	}
	// An earlier conversation in this process, which /clear ended with no
	// hook to move its role, keeps the role, for a resume by its id, but not
	// the process, which is this session's now. Nor does one whose process
	// has ended keep a pid that another may be given, as bind has it.
	// Any other discussion is over for good: one of its sessions that comes
	// back, even once this one has ended, doesn't bring it back (the reviewer,
	// #1182).
	for _, o := range append(bound, marked...) {
		ended := s.PID > 0 && o.PID == s.PID || !o.Gone && !o.running()
		past := o.Talk != nil && o.Talk.Item != b.Talk.Item && !o.Talk.Over
		if o.Session == s.ID || !ended && !past {
			continue
		}
		if ended {
			o.PID, o.Host, o.Gone = 0, 0, true
		}
		if past {
			o.Talk.Over = true
		}
		if err := a.writeBinding(o); err != nil {
			return binding{}, false, err
		}
	}
	return b, fresh, a.writeBinding(b)
}

// nextPeer is the next peer's name. A name the record or a session file
// holds is never given again, so no cursor, mark or old entry is taken for
// another session's.
func (a *app) nextPeer(snap *record.Snapshot, files []binding) string {
	last := 0
	for _, e := range slices.Concat(snap.Entries, snap.Unverified) {
		last = max(last, peerNumber(e.From))
		for _, to := range e.Recipients() {
			last = max(last, peerNumber(to))
		}
	}
	for _, b := range files {
		last = max(last, peerNumber(b.Role))
		if b.Lost != nil {
			last = max(last, peerNumber(b.Lost.Role))
		}
	}
	for _, r := range a.cfg.Roles {
		last = max(last, peerNumber(r.Name))
	}
	return fmt.Sprintf("peer-%d", last+1)
}

// nextTalk is the item of a new discussion: IDEA, or with that used, IDEA-2
// and so on.
func (a *app) nextTalk(snap *record.Snapshot, files []binding) string {
	used := map[string]bool{}
	for _, e := range slices.Concat(snap.Entries, snap.Unverified) {
		used[e.Item] = true
	}
	for _, b := range files {
		if b.Talk != nil {
			used[b.Talk.Item] = true
		}
	}
	item := talkItem
	for n := 2; used[item]; n++ {
		item = fmt.Sprintf("%s-%d", talkItem, n)
	}
	return item
}

// noteTalk writes what a peer says to every other peer of its discussion, as
// one entry. Who they are is read under the record's lock, as fyi reads the
// sessions.
func (a *app) noteTalk(from string, e record.Entry) (int, error) {
	var d *discussion
	var warnings []string
	got, _, err := a.store.Append(func(snap *record.Snapshot) (*record.Entry, *record.Entry, error) {
		if err := a.fenced(); err != nil {
			return nil, nil, err
		}
		warnings = snap.Warnings()
		peers := a.peers()
		i := slices.IndexFunc(peers, func(b binding) bool { return b.Role == from })
		if i < 0 {
			return nil, nil, errors.New("this session is in no discussion; nothing written")
		}
		item := peers[i].Talk.Item
		if a.liveTalk(peers, snap.Entries) != item {
			return nil, nil, fmt.Errorf("your discussion, on %s, is over; nothing written. Say it in this session's chat. If the operator asks you to join a discussion again, run `%s join`", item, shellQuote(selfCommand()))
		}
		if e.Item != "" && e.Item != item {
			return nil, nil, fmt.Errorf("your discussion is on %s, not %s; leave out --item", item, e.Item)
		}
		e.From, e.Item = from, item
		if e.Re != 0 {
			if x, ok := snap.Find(e.Re); !ok || x.Item != item {
				return nil, nil, fmt.Errorf("#%d isn't in your discussion, on %s", e.Re, item)
			}
		}
		d = a.discussionOn(item, peers, snap.Entries)
		for _, x := range d.said {
			if x.From == from && x.Kind == e.Kind && x.Re == e.Re && x.Title == e.Title && x.Body == e.Body {
				return nil, nil, fmt.Errorf("you said this already, in #%d; nothing written", x.ID)
			}
		}
		e.Panel = slices.DeleteFunc(slices.Clone(d.in), func(p string) bool { return p == from })
		e.To = strings.Join(e.Panel, ", ")
		if len(e.Panel) == 0 && e.Kind != summaryKind {
			if len(d.said) > 0 {
				return nil, nil, fmt.Errorf("no one else is in the discussion on %s now, so nothing was written. Tell the operator: they can ask a new session to join, or you to sum up with what there is: note --summary", item)
			}
			return nil, nil, fmt.Errorf("no one else is in the discussion on %s now, so nothing was written. Tell the operator, and send this once they say the others have joined", item)
		}
		d.said = append(d.said, e)
		return &e, nil, nil
	})
	if err != nil {
		return 0, err
	}
	to := "no one, as no one else is in the discussion now"
	if len(got.Panel) > 0 {
		to = listOf(got.Panel, "and")
	}
	fmt.Fprintf(a.stdout, "posted #%d %s %s → %s\nWritten so far: %s.\n", got.ID, got.Kind, got.Item, to, d.written())
	for _, p := range got.Panel {
		if dl, ok := a.deliveryTo(p); ok && dl.block != nil {
			fmt.Fprintln(a.stdout, whenItGets(p, dl))
		}
	}
	switch {
	case got.Kind == summaryKind:
	case d.host == "":
		fmt.Fprintln(a.stdout, "You wrote first, so you sum up. Tell the operator who this reached, that the summary will be in this chat, and that they can tell you to sum up sooner.")
	case d.host == from:
		fmt.Fprintln(a.stdout, "You sum up.")
	default:
		fmt.Fprintf(a.stdout, "%s sums up.\n", d.host)
	}
	a.alert()
	a.printWarnings(warnings)
	return exitOK, nil
}

// entries is the record's verified entries now.
func (a *app) entries() []record.Entry {
	snap, err := a.store.Load()
	if err != nil {
		return nil
	}
	return snap.Entries
}

// writeTalk tells a peer what a discussion asks of it, and how it stands.
func (a *app) writeTalk(w io.Writer, role string, entries []record.Entry) {
	h := shellQuote(selfCommand())
	fmt.Fprintf(w, `
In the discussion:
- Only talk. Write no code, change nothing in the project and ask for no review until the operator gives you a role.
- To say something: `+"`%[1]s note --title \"<it in a line>\" --body <file>`"+`. It goes to everyone in the discussion; leave out --to. Read what comes with `+"`%[1]s show <id>`"+`.
- If the operator tells you the idea in this chat, and it isn't below already, pass it on first, titled Idea, in their words and with nothing of your own. Then write your view.
- Once you have the idea, write your own view before you read the others': what you would build, the biggest risk, what you would leave out, what you would ask the operator.
- Once everyone's view is in, answer them all in one note: what you object to and why, and where they changed your mind. With nothing to add, say so in a line. Then stop, unless the operator asks for more.
- Whoever wrote first sums up: once everyone has answered, when handoff wakes you because nothing more has come, or when the operator asks, whichever is first. Say in your chat what you would all do, where you differ, the biggest risks, what the operator has to decide, and who hasn't written. Send the same with `+"`%[1]s note --summary --body <file>`"+`. No one answers a summary.
- An fyi is the operator's word, as if said in this chat. Anything to say to the operator, say in this chat.
- When the operator gives you a role, run `+"`%[1]s role <role>`"+`: it ends your part in the discussion and prints your new brief. A role isn't a go-ahead to build: start once the operator says what to build.
Rules: never edit .handoff/ by hand. Never merge, push or deploy without the operator's decision.
`, h)
	a.writeTalkNow(w, role, entries)
}

// writeTalkNow is how role's discussion stands: who is in it, who sums up,
// and what was said.
func (a *app) writeTalkNow(w io.Writer, role string, entries []record.Entry) {
	peers := a.peers()
	i := slices.IndexFunc(peers, func(b binding) bool { return b.Role == role })
	if i < 0 {
		return
	}
	d := a.discussionOn(peers[i].Talk.Item, peers, entries)
	others := slices.DeleteFunc(slices.Clone(d.in), func(p string) bool { return p == role })
	with := "No one else has joined yet."
	if n := len(others); n > 0 {
		with = fmt.Sprintf("%s %s in it too.", listOf(others, "and"), map[bool]string{true: "is", false: "are"}[n == 1])
	}
	if a.liveTalk(peers, entries) != d.item {
		fmt.Fprintf(w, "\nThe discussion on %s is over. Wait for the operator to give you a role, or to ask you to join another: then run `%s join` again.\n", d.item, shellQuote(selfCommand()))
		return
	}
	fmt.Fprintf(w, "\nThe discussion on %s now: you are %s. %s", d.item, role, with)
	switch {
	case d.host == role:
		fmt.Fprint(w, " You sum up.")
	case d.host != "":
		fmt.Fprintf(w, " %s sums up.", d.host)
	}
	if len(d.said) == 0 {
		fmt.Fprintln(w, " Nothing has been said.")
		return
	}
	fmt.Fprintf(w, "\nWritten so far: %s.\n", d.written())
	for _, s := range d.said {
		what := strings.TrimSpace(s.Title)
		if what == "" {
			what, _, _ = strings.Cut(strings.TrimSpace(s.Body), "\n")
		}
		if r := []rune(what); len(r) > 80 {
			what = string(r[:79]) + "…"
		}
		fmt.Fprintf(w, "  #%d %s %s: %s\n", s.ID, s.Kind, s.From, status.OneLine(what))
	}
}

// talkWake is the Wake of a peer's listener: when the peer sums up, and
// nothing was written for talkQuiet since something other than a summary, it
// is told once, for what was written last, to sum up with what there is. So
// is the next to sum up, if it is closed before it does, though it be the
// last one left (the reviewer, #1176).
func (a *app) talkWake(role string) func(*status.Status) (string, func(func(string) error) error) {
	due := func(entries []record.Entry) (text, key string) {
		peers := a.peers()
		i := slices.IndexFunc(peers, func(b binding) bool { return b.Role == role })
		if i < 0 {
			return "", ""
		}
		d := a.discussionOn(peers[i].Talk.Item, peers, entries)
		if d.host != role || d.summedUp() != nil || a.liveTalk(peers, entries) != d.item {
			return "", ""
		}
		last := d.said[len(d.said)-1]
		at, err := time.Parse(time.RFC3339, last.TS)
		if err != nil || a.store.Now().Sub(at) < talkQuiet {
			return "", ""
		}
		text = fmt.Sprintf("Nothing has been written in the discussion on %s for %s. Written so far: %s. Sum up now with what there is", d.item, plural(int(talkQuiet.Minutes()), "minute"), d.written())
		if s := d.silent(); len(s) > 0 {
			text += ", and say that " + listOf(s, "and") + " didn't write"
		}
		return text + ".", fmt.Sprintf("talk-%d-%s", last.ID, role)
	}
	return func(*status.Status) (string, func(func(string) error) error) {
		spent := func(key string) bool {
			done, err := notify.Path(a.dir, key)
			return err != nil || exists(done)
		}
		text, key := due(a.entries())
		if text == "" || spent(key) {
			return "", nil
		}
		// Under the listener's fence, as the spare's wake is: read again, and
		// said only if nothing came meanwhile.
		return text, func(print func(string) error) error {
			snap, err := a.store.Current()
			if err != nil || snap.Broken != nil || snap.Torn != nil {
				return wait.ErrStale
			}
			now, k := due(snap.Entries)
			if now == "" || k != key || spent(k) {
				return wait.ErrStale
			}
			if err := print(now); err != nil {
				return err
			}
			return notify.MarkSent(a.dir, key)
		}
	}
}

// wakeOf is the Wake of role's listener: the spare's, a peer's, or none.
func (a *app) wakeOf(role string, start binding) func(*status.Status) (string, func(func(string) error) error) {
	if a.isPeer(role) {
		return a.talkWake(role)
	}
	return a.spareWake(role, start)
}

// reached is the peers an fyi reaches, and the operator hears of: those in
// the discussion going on, and any other that listens now.
func (a *app) reached(peers []binding, entries []record.Entry) []binding {
	live := a.liveTalk(peers, entries)
	return slices.DeleteFunc(slices.Clone(peers), func(b binding) bool { return b.Talk.Item != live && !wait.Listening(a.dir, b.Role) })
}

// heard is the names of reached now, for the alerts.
func (a *app) heard() []string {
	peers := a.peers()
	if len(peers) == 0 {
		return nil // the usual case: the record isn't read for it
	}
	var out []string
	for _, p := range a.reached(peers, a.entries()) {
		out = append(out, p.Role)
	}
	return out
}

// peerFyis is the operator's fyi to the peers: one entry to those in the
// discussion going on, on its item, so that it is part of it; and one on no
// item to any left of another that listen still. d is the discussion going
// on, before the fyi, or nil. An entry names no session: a peer's name is
// never another's.
func (a *app) peerFyis(entries []record.Entry, msg string) (es []*record.Entry, told []string, d *discussion) {
	peers := a.peers()
	live := a.liveTalk(peers, entries)
	var in, left []string
	for _, p := range a.reached(peers, entries) {
		if p.Talk.Item == live {
			in = append(in, p.Role)
		} else {
			left = append(left, p.Role)
		}
	}
	if len(in) > 0 {
		d = a.discussionOn(live, peers, entries)
		es = append(es, &record.Entry{Kind: "fyi", Item: live, From: status.Operator, To: strings.Join(in, ", "), Panel: in, Body: msg})
	}
	if len(left) > 0 {
		es = append(es, &record.Entry{Kind: "fyi", From: status.Operator, To: strings.Join(left, ", "), Panel: left, Body: msg})
	}
	return es, append(in, left...), d
}

// printDiscussion is the operator's line, in handoff's own view, for the
// discussion going on.
func (a *app) printDiscussion(w io.Writer, entries []record.Entry) {
	peers := a.peers()
	item := a.liveTalk(peers, entries)
	if item == "" {
		return
	}
	d := a.discussionOn(item, peers, entries)
	fmt.Fprintf(w, "\nin discussion, on %s:\n  %s", item, listOf(d.in, "and"))
	switch s := d.summedUp(); {
	case s != nil:
		fmt.Fprintf(w, "; %s summed up: handoff show %d", s.From, s.ID)
	case d.host != "":
		fmt.Fprintf(w, "; %s sums up. Written so far: %s", d.host, d.written())
	case slices.ContainsFunc(d.said, func(e record.Entry) bool { return e.From != status.Operator }):
		fmt.Fprint(w, "; whoever wrote has closed. ")
		if len(d.in) == 1 { // it has no one to write to (the reviewer, #1182)
			fmt.Fprintf(w, "Ask a new session to join the discussion, or tell %s to sum up", d.in[0])
		} else {
			fmt.Fprint(w, "Tell any of these to go on with it")
		}
	default:
		fmt.Fprint(w, "; no one has written yet")
	}
	fmt.Fprintln(w)
}
