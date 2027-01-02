package main

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/dre4success/handoff/internal/record"
	"github.com/dre4success/handoff/internal/status"
	"github.com/dre4success/handoff/internal/wait"
)

// The operator's latest word (H45, row 125). A listener gives an entry only
// when a turn ends, so within a long turn an agent can act on an fyi the
// operator has since corrected. inbox shows what the operator sent that the
// session hasn't been given, and the other commands remind it.

// wordLimit is how many of the operator's entries are shown, the newest: a
// role that never listened has every decision the operator ever sent it. The
// ids of older ones are listed, so none is out of reach.
const wordLimit = 5

// ungiven lists what the operator sent the caller's session that it hasn't
// been given, with the role it acts as. A session with no role, or one that
// lost it, has none, and so do the operator and the spare, which is sent
// nothing. An error says that what is ungiven can't be told.
func (a *app) ungiven(st *status.Status) (role string, es []record.Entry, err error) {
	s := callerSession()
	if a.hookOf != nil {
		s = *a.hookOf
	}
	b, ok := a.readBinding(s.ID)
	if _, lost := a.markOf(b, ok, s.ID); lost {
		return "", nil, nil
	}
	// As roleOfSession resolves it: the binding, HANDOFF_ROLE and --as must
	// agree, or the caller acts as no one, and sees no one's word. --for is
	// only a view, and confers no role (the reviewer, #1019). The binding is
	// read after the record, so a session that changed roles while its
	// command ran gets nothing sent to the old one since (#1025).
	if a.fence != nil && (!ok || b.Gen != a.fence.Gen) {
		return "", nil, nil
	}
	for _, r := range []string{a.acts, b.Role, os.Getenv("HANDOFF_ROLE"), a.as} {
		if r != "" && role != "" && r != role {
			return "", nil, nil
		}
		role = cmp.Or(role, r)
	}
	if _, listed := a.cfg.role(role); !listed && !a.isPeer(role) {
		return "", nil, nil
	}
	cur, err := wait.ReadCursor(a.dir, role)
	if err != nil {
		return role, nil, err
	}
	return role, st.FromOperator(role, cur, s.ID, b.Was), nil
}

// newest splits es at the newest wordLimit, and gives the ids of the rest.
func newest(es []record.Entry) (older []string, show []record.Entry) {
	n := max(len(es)-wordLimit, 0)
	return idsOf(es[:n]), es[n:]
}

func idsOf(es []record.Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, fmt.Sprintf("#%d", e.ID))
	}
	return out
}

// printUngiven shows, with role's inbox, the operator's entries the session
// hasn't been given, each fyi whole. Only the session that acts as role sees
// them: they are for it, not for whoever looks at its inbox. What isn't all
// there is named, to read with show.
func (a *app) printUngiven(w io.Writer, st *status.Status, role string) {
	own, es, err := a.ungiven(st)
	switch {
	case own != role:
		return
	case err != nil:
		// Never as if there were none (the reviewer, #1012).
		fmt.Fprintf(w, "\nfrom the operator: can't tell whether there is anything not given to you yet: %v\n", err)
		return
	case len(es) == 0:
		return
	}
	fmt.Fprintln(w, "\nfrom the operator, not given to you yet:")
	h := shellQuote(selfCommand())
	older, show := newest(es)
	if len(older) > 0 {
		fmt.Fprintf(w, "  %d older, to read with `%s show <id>`: %s\n", len(older), h, strings.Join(older, ", "))
	}
	var part []record.Entry
	for _, e := range show {
		text, whole := status.Given(e)
		if !whole {
			part = append(part, e)
		}
		fmt.Fprintf(w, "  %s\n", strings.ReplaceAll(text, "\n", "\n  "))
	}
	if len(part) > 0 {
		fmt.Fprintf(w, "  Not all of %s is here: read it with `%s show <id>`.\n", listOf(idsOf(part), "and"), h)
	}
}

// reminds are the commands that remind an agent of the operator's word;
// those that write say it came after what they wrote.
var (
	remindsRead  = []string{"show", "log"}
	remindsWrite = []string{"post", "claim", "reply", "note", "withdraw", "merged"}
)

// remind tells the agent, on stderr, what the operator sent that it hasn't
// been given, a line each, once a command is done. It refuses nothing: a
// refused agent could go on only by ending its turn, or by moving the cursor
// past entries it was never given.
func (a *app) remind(args []string, wrote bool) {
	cmd := args[0]
	if a.store == nil || !slices.Contains(remindsRead, cmd) && !slices.Contains(remindsWrite, cmd) {
		return
	}
	testPause("remind") // for tests: a reminder held after its command, as a role moves
	snap, err := a.store.Load()
	if err != nil {
		return // the command has said so
	}
	_, es, err := a.ungiven(status.Compute(snap.Entries))
	if err != nil {
		fmt.Fprintf(a.stderr, "handoff: can't tell whether the operator sent you anything not given to you yet: %v\n", err)
		return
	}
	if cmd == "show" && wrote {
		// The one it just showed needs no reminder.
		es = slices.DeleteFunc(es, func(e record.Entry) bool {
			id, err := parseID(args[len(args)-1])
			return err == nil && id == e.ID
		})
	}
	if len(es) == 0 {
		return
	}
	h := shellQuote(selfCommand())
	fmt.Fprintf(a.stderr, "handoff: the operator sent you this, not given to you yet; read each with `%s show <id>`:\n", h)
	older, show := newest(es)
	if len(older) > 0 {
		fmt.Fprintf(a.stderr, "  %d older: `%s inbox` lists them\n", len(older), h)
	}
	for _, e := range show {
		fmt.Fprintf(a.stderr, "  %s\n", status.Glimpse(e))
	}
	if wrote && slices.Contains(remindsWrite, cmd) {
		fmt.Fprintln(a.stderr, "  What you just wrote is already in the record. If this changes it, say so with a note.")
	}
}

// entryLine is the first line of an entry as a listener prints it; what
// follows it, such as an fyi's text, is indented.
var entryLine = regexp.MustCompile(`(?m)^(#\d+) (\S+) .*$`)

// cutFyi matches an fyi's line that Given cut.
var cutFyi = regexp.MustCompile(`…( \(re #\d+\))?$`)

// readHint says, for what a hook's listener gave, which entries to read with
// show: every one but an fyi given whole.
func readHint(out, h string) string {
	var read []string
	whole := 0
	for _, m := range entryLine.FindAllStringSubmatch(out, -1) {
		if m[2] == "fyi" && !cutFyi.MatchString(m[0]) {
			whole++
			continue
		}
		read = append(read, m[1])
	}
	switch {
	case whole+len(read) == 0:
		return "Act on it as your brief says." // a peer's wake to sum up (H54)
	case whole == 0:
		return fmt.Sprintf("Read each with `%s show <id>` and act on it as your brief says.", h)
	case len(read) == 0:
		return "That is all of it: act on it as your brief says."
	}
	return fmt.Sprintf("Read %s with `%s show <id>`; any other fyi here is whole. Act on each as your brief says.", listOf(read, "and"), h)
}
