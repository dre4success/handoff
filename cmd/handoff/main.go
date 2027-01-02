// Command handoff lets two coding agents hand work to each other through an
// append-only record that a person can read. It never calls a model, never
// starts or messages an agent, and never drives the work (proposal §4).
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/dre4success/handoff/internal/gitx"
	"github.com/dre4success/handoff/internal/record"
	"github.com/dre4success/handoff/internal/status"
)

const usage = `usage: handoff [command] [flags]

For you, the operator:

  (none)  in a project: what waits for your decision, and what is in review;
          at a terminal, decide each
  decide  <item|id> --approve|--deny [--note text | --body file]   at a terminal;
          --deny on work approved and not merged holds it
  fyi     "<message>"           at a terminal: tell every agent with a session at once;
          they act on it and don't reply
  away    "<go-ahead>"          at a terminal: go away, approving in advance each item
          once every reviewer asked approves it at one commit; every agent
          with a session is told
  back                          at a terminal: end the go-ahead; says what became of
          what it approved
  log     <item>                how an item stands, then every entry on it, a line each
  show    <id>                  one entry, whole
  init    [--roles implementer,reviewer,reviewer-2] [--reviewers <roles>] [--main <branch>]
          (every role reviews but implementer; main, else master)
  roles   add <role>...         add roles to the record, such as a second reviewer
  settings claude|codex|antigravity [--global | --as <role>]   settings that keep a CLI's sessions
          on duty: --global for every project, else this one; without --as,
          each session takes the role the operator gives it (Antigravity
          takes no --as)
  repair                        fix the record after a crash
  version                       the version of handoff installed
  help

For agents:

  brief   [--for role]          an agent's duty, its loop and what waits for it
  role    [<role>]              in an agent's session: take the role the operator gave it, or show it
  join                          in an agent's session with no role, when the operator asks: join the
          discussion of an idea. note then goes to everyone in it, with no
          --to; note --summary sums it up
  inbox   [--for role] [--quiet]
  wait    [--for role] [--timeout 25m] [--emit]
  post    --item W31 --to reviewer[,reviewer-2] --commit <ref> --title T --body file
          [--base <ref>] [--on <branch>] [--parents a,b] [--supersedes <id>[,<id>]] [--key k]
  claim   <id>
  reply   <id> --verdict APPROVE|CHANGES|QUESTION --commit <sha> --body file [--key k]
  note    [--item W31] --to <role|operator> [--re <id>] [--title T] --body file [--key k]
  merged  <item|id> <sha>       after a squash or rebase merge: record approved work merged as <sha>
  withdraw <id> [--note text]   withdraw a request of yours that no longer needs an answer, such
          as one still open once its item is merged or dropped
  hook    listen|brief|notify   run by a CLI's hooks, as settings prints

The caller's role comes from --as <role>, HANDOFF_ROLE, or the role the operator gave
its session (handoff role). Those given must agree. --body - reads stdin.
decide, fyi, away, back, and handoff on its own, need no role: with none, outside an agent's
session, the caller is the operator.

Exit codes: 0 done; 1 inbox --quiet: something waits; 2 refused or failed;
3 wait timed out; 4 wait: another wait for the role is already listening.
`

const (
	exitOK      = 0
	exitWaiting = 1
	exitRefused = 2
	// exitListening: another process already waits for the role (row 67).
	exitListening = 4
	maxBody       = 1 << 20
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type app struct {
	name   string
	stdin  *os.File
	stdout io.Writer
	stderr io.Writer
	cwd    string
	dir    string // the record directory
	cfg    *config
	store  *record.Store
	quiet  time.Duration // config.json's quiet_after
	// fence is the binding the caller's role was resolved from, if any: a
	// write rechecks it under the record's lock, so it can't land after the
	// role moved (row 107).
	fence        *binding
	fenceSession string // the session resolved, if any, so a write can see it marked meanwhile
	// opened is when the command opened the record, from a session bound
	// then (openedSession, at openedGen): a permission report from no later
	// is answered once the command ends (row 110; reviewer-2, #610).
	opened        time.Time
	openedSession string
	openedGen     int64
	// hookCLI is the CLI a hook's input names when its environment may not:
	// Antigravity names its session on stdin, and may leave
	// ANTIGRAVITY_CONVERSATION_ID unset (reviewer-3, #710).
	hookCLI string
	// acts is the role the command resolved for itself, if it did. With
	// --for it resolves none, and as is what its --as named.
	acts, as string
	// hookOf is the session a hook runs for, as its stdin names it: its
	// environment may name another, or none (the reviewer, #1012).
	hookOf *session
}

// cli is the CLI of the session this command runs for: as its hook's input
// names it, else as its environment does (sessionCLI).
func (a *app) cli() string {
	if a.hookCLI != "" {
		return a.hookCLI
	}
	return sessionCLI()
}

func run(args []string, stdin *os.File, stdout, stderr io.Writer) int {
	asksHelp := func(arg string) bool { return arg == "-h" || arg == "-help" || arg == "--help" }
	// A command's help, once it is known to be one. With more after the flag
	// it is the command's to read: fyi and away take a message (row 93).
	of := len(args) == 2 && asksHelp(args[1])
	if len(args) > 0 && (args[0] == "help" || asksHelp(args[0]) || args[0] == "version" && of) {
		fmt.Fprint(stdout, usage) // asked for, so it can be paged; after a mistake it goes to stderr (H50)
		return exitOK
	}
	if len(args) > 0 && (args[0] == "version" || args[0] == "--version") {
		fmt.Fprintln(stdout, "handoff", version())
		return exitOK
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "handoff:", err)
		return exitRefused
	}
	if len(args) == 0 {
		// On its own: the operator's view of the project, or the usage outside one.
		a := &app{name: "handoff", stdin: stdin, stdout: stdout, stderr: stderr, cwd: cwd}
		if err := a.open(); err != nil {
			fmt.Fprintf(stderr, "%s\nhandoff: %v\n", usage, err)
			return exitRefused
		}
		code, err := a.cmdHome()
		a.answered()
		if err != nil {
			fmt.Fprintf(stderr, "handoff: %v\n", err)
			return exitRefused
		}
		return code
	}
	a := &app{name: args[0], stdin: stdin, stdout: stdout, stderr: stderr, cwd: cwd}
	cmds := map[string]func([]string) (int, error){
		"init": a.cmdInit, "post": a.cmdPost, "claim": a.cmdClaim, "reply": a.cmdReply,
		"note": a.cmdNote, "decide": a.cmdDecide, "fyi": a.cmdFyi, "away": a.cmdAway, "back": a.cmdBack, "inbox": a.cmdInbox, "wait": a.cmdWait,
		"show": a.cmdShow, "log": a.cmdLog, "repair": a.cmdRepair, popupCmd: a.cmdPopup,
		"brief": a.cmdBrief, "hook": a.cmdHook, "settings": a.cmdSettings, "role": a.cmdRole,
		"join": a.cmdJoin, "roles": a.cmdRoles, "merged": a.cmdMerged, "withdraw": a.cmdWithdraw,
	}
	cmd, ok := cmds[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "handoff: unknown command %q\n\n%s", args[0], usage)
		return exitRefused
	}
	if of {
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	code, err := cmd(args[1:])
	if a.asked() {
		a.answered()
	}
	if !errors.Is(err, flag.ErrHelp) {
		defer a.remind(args, err == nil)
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, usage)
		return exitOK
	case err != nil:
		fmt.Fprintf(stderr, "handoff %s: %v\n", args[0], err)
		return exitRefused
	}
	return code
}

// version is the module version handoff was built from (row 81): the tag,
// such as v0.1.0, when installed with go install …@v0.1.0 or @latest. Built
// in a clone, it is the tag at a tag and a pseudo-version made from the
// commit otherwise; built in a linked worktree, (devel).
func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

// config is .handoff/config.json.
type config struct {
	V     int       `json:"v"`
	Roles []roleCfg `json:"roles"`
	Main  string    `json:"main"`
	// QuietAfter is how long a move may be owed before the operator hears about it.
	// Records made before it existed have none, which means 30 minutes.
	QuietAfter string `json:"quiet_after,omitempty"`
}

const defaultQuiet = 30 * time.Minute

func (c *config) quiet() (time.Duration, error) {
	if c.QuietAfter == "" {
		return defaultQuiet, nil
	}
	d, err := time.ParseDuration(c.QuietAfter)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("quiet_after %q in config.json is not a positive duration such as 30m", c.QuietAfter)
	}
	return d, nil
}

type roleCfg struct {
	Name    string `json:"name"`
	Reviews bool   `json:"reviews"`
}

func (c *config) role(name string) (roleCfg, bool) {
	for _, r := range c.Roles {
		if r.Name == name {
			return r, true
		}
	}
	return roleCfg{}, false
}

// asked says whether the session the environment names ran this command: not a
// hook, which its CLI runs for the session on its stdin, nor the pop-up's
// helper, which has the environment of whatever started it, such as a hook
// (the reviewer, #1194).
func (a *app) asked() bool { return a.name != "hook" && a.name != popupCmd }

// open finds the record from any worktree and reads the configuration.
func (a *app) open() error {
	dir, err := gitx.RecordDir(a.cwd)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no record at %s; run `handoff init` first", dir)
	}
	if err != nil {
		return err
	}
	var c config
	if err := json.Unmarshal(b, &c); err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(dir, "config.json"), err)
	}
	quiet, err := c.quiet()
	if err != nil {
		return err
	}
	a.dir, a.cfg, a.store, a.quiet = dir, &c, record.New(dir), quiet
	if s := callerSession(); s.ID != "" && a.opened.IsZero() {
		a.opened = time.Now() // before the binding is read
		if b, ok := a.readBinding(s.ID); ok && b.Role != "" {
			a.openedSession, a.openedGen = s.ID, b.Gen
			if a.asked() && !b.running() {
				// It runs this command, so it is there, though the process
				// noted for it has ended, as the host of a Codex or an
				// Antigravity session may: noted here, whatever the command,
				// so the others can write to it (the reviewer, #1182,
				// #1188). A hook notes its own session (sessionRole).
				a.update(s, b.Role)
			}
		}
	}
	a.track()
	return nil
}

// role resolves the caller's role from --as, HANDOFF_ROLE and the role the operator
// gave its session (row 73). Those given must agree.
func (a *app) role(as string) (string, error) {
	r, _, err := a.roleOf(as)
	return r, err
}

// roleOf is role, and says whether the role is the one the operator gave the caller's
// session, from the same reading of its binding (row 75).
func (a *app) roleOf(as string) (string, bool, error) {
	return a.roleOfSession(callerSession(), as)
}

// roleOfSession is roleOf for session s: the caller's, or a hook's from its
// stdin (reviewer-3, #371).
func (a *app) roleOfSession(s session, as string) (string, bool, error) {
	env := os.Getenv("HANDOFF_ROLE")
	// One reading of s's binding: marked or bound, never a moment between
	// (reviewer-3, #371). A session that lost its role may do nothing as any
	// role, until the operator gives it one again (row 107).
	var given string
	b, ok := a.readBinding(s.ID)
	if m, lost := a.markOf(b, ok, s.ID); lost {
		return "", false, lostErr(m)
	}
	if ok && b.Role != "" {
		given = b.Role
		if b.Gone {
			// A session resumed by its id, before any hook of it ran: its
			// first command notes its new process (the reviewer, #379). The
			// generation stays, so the fence is unchanged.
			a.update(s, b.Role)
		}
		a.fence = &b
		testPause("write") // a write held after its role is resolved
	}
	a.fenceSession = s.ID
	if a.isSpare(as) || a.isSpare(env) {
		// Even in the spare's own session: it is named only by its binding
		// (H35; reviewer-3, #804).
		return "", false, fmt.Errorf("the spare is the session the operator names with `%s role spare` in it; --as spare and HANDOFF_ROLE=spare are refused", shellQuote(selfCommand()))
	}
	if a.isPeer(as) || a.isPeer(env) {
		return "", false, peerByName(as, env)
	}
	r := as
	switch {
	case env != "" && as != "" && env != as:
		return "", false, fmt.Errorf("--as %s and HANDOFF_ROLE=%s differ; refused", as, env)
	case given != "" && as != "" && given != as:
		return "", false, fmt.Errorf("--as %s, but this session's role is %s (handoff role); refused", as, given)
	case given != "" && env != "" && given != env:
		return "", false, fmt.Errorf("HANDOFF_ROLE=%s, but this session's role is %s (handoff role); refused", env, given)
	case r == "" && env != "":
		r = env
	case r == "":
		r = given
	}
	if r == "" && s.ID != "" {
		return "", false, errors.New("no role: when the operator gives this session one, run `handoff role <role>`")
	}
	if r == "" {
		return "", false, errors.New("no role: pass --as <role>, or set HANDOFF_ROLE")
	}
	if r == status.Operator {
		return r, false, nil
	}
	if a.isSpare(r) {
		// The operator names the spare in its session, so it comes only
		// from that session's binding, never --as or HANDOFF_ROLE (H35).
		if given != r {
			return "", false, fmt.Errorf("the spare is the session the operator names with `%s role spare` in it; --as spare and HANDOFF_ROLE=spare are refused", shellQuote(selfCommand()))
		}
		return r, true, nil
	}
	if a.isPeer(r) {
		a.acts = r // from its session's binding alone, as the spare (H54)
		return r, true, nil
	}
	if _, ok := a.cfg.role(r); !ok {
		return "", false, fmt.Errorf("unknown role %q; the roles are %s", r, a.roleNames())
	}
	a.acts = r
	return r, given != "" && r == given, nil
}

// isSpare says whether name is the built-in spare (H35). A project whose
// config already lists a role named spare keeps it as that role.
func (a *app) isSpare(name string) bool {
	if name != status.Spare {
		return false
	}
	_, listed := a.cfg.role(name)
	return !listed
}

// peerByName is the refusal of a peer named by --as or HANDOFF_ROLE, in its own
// session too, as the spare is refused (H54; reviewer-2, #1177).
func peerByName(as, env string) error {
	return fmt.Errorf("%s is a session's name in a discussion, and handoff knows that session by itself: leave out --as and HANDOFF_ROLE", cmp.Or(as, env))
}

// writer is role, for a command that writes as the role it resolves. The
// spare holds no work, so it writes nothing as the spare (H35). A peer only
// talks, so it writes only notes (H54).
func (a *app) writer(as string) (string, error) {
	r, err := a.role(as)
	if err == nil && a.isSpare(r) {
		return "", errors.New("the spare holds no work, so it writes nothing to the record; it waits until a seat needs it")
	}
	if err == nil && a.isPeer(r) && a.name != "note" {
		return "", fmt.Errorf("you're in a discussion, as %s, with no role: a peer only writes notes to the others. Nothing is asked for, reviewed or approved until the operator gives you a role", r)
	}
	return r, err
}

// fenced checks, inside a write's build, under the record's lock, that the
// caller still holds the role it was resolved with: the same binding, at the
// same generation. bind moves a role under that lock too, so a write that
// began before a move and ends after it is refused (row 107).
func (a *app) fenced() error {
	if a.fence == nil {
		// A role fixed by --as or HANDOFF_ROLE, with no binding: as before,
		// unless the session was marked since (reviewer-3, #371), or was
		// given another role, or joined a discussion (the reviewer, #1182).
		b, ok := a.readBinding(a.fenceSession)
		if m, lost := a.markOf(b, ok, a.fenceSession); lost {
			return lostErr(m)
		}
		if ok && b.Role != "" && a.acts != "" && b.Role != a.acts {
			return fmt.Errorf("this session became %s while this command ran as %s; nothing written", b.Role, a.acts)
		}
		return nil
	}
	b, ok := a.readBinding(a.fence.Session)
	switch {
	case ok && b.Lost != nil && b.Role == "":
		return lostErr(b.Lost)
	case !ok || b.Role != a.fence.Role || b.Gen != a.fence.Gen:
		return fmt.Errorf("this session's role %s moved while this command ran; nothing written", a.fence.Role)
	}
	return nil
}

func (a *app) roleNames() string {
	var names []string
	for _, r := range a.cfg.Roles {
		names = append(names, r.Name)
	}
	return strings.Join(names, ", ")
}

// addressee checks a --to value: a configured role, or the operator if allowed.
func (a *app) addressee(to, from string, operatorOK bool) error {
	switch {
	case to == "":
		return errors.New("--to is required")
	case to == from:
		return fmt.Errorf("--to %s is the caller's own role", to)
	case to == status.Operator && operatorOK:
		return nil
	case to == status.Operator:
		return errors.New("a request cannot go to the operator; use `handoff note --to operator`")
	case a.isSpare(to):
		return errors.New("nothing is sent to the spare: it holds no work until it takes a seat (H35)")
	case a.isPeer(to):
		return fmt.Errorf("%s is in a discussion, with no role, so only the others in it write to it", to)
	}
	if _, ok := a.cfg.role(to); !ok {
		return fmt.Errorf("unknown role %q; the roles are %s", to, a.roleNames())
	}
	return nil
}

// parse accepts flags before, between and after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos, args = append(pos, args[0]), args[1:]
	}
}

func oneID(pos []string) (int64, error) {
	if len(pos) != 1 {
		return 0, errors.New("give exactly one entry id")
	}
	return parseID(pos[0])
}

func parseID(s string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(s, "#"), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%q is not an entry id", s)
	}
	return id, nil
}

// readBody reads --body: a file, or stdin for "-".
func (a *app) readBody(path string) (string, error) {
	if path == "" {
		return "", errors.New("--body is required")
	}
	var r io.Reader
	if path == "-" {
		r = a.stdin
	} else {
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, maxBody+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxBody {
		return "", fmt.Errorf("the body is over %d bytes", maxBody)
	}
	if strings.TrimSpace(string(b)) == "" {
		return "", errors.New("the body is empty")
	}
	return string(b), nil
}

func (a *app) warn(snap *record.Snapshot) {
	for _, m := range snap.Warnings() {
		fmt.Fprintln(a.stderr, "handoff: "+m)
	}
}

// receipt prints what was written, or the existing entry a retry matched.
func (a *app) receipt(e record.Entry, existed bool) {
	verb := "posted"
	if existed {
		verb = "exists"
	}
	fmt.Fprintf(a.stdout, "%s %s\n", verb, status.Summary(e))
}
