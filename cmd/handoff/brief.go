package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/dre4success/handoff/internal/status"
)

// The brief (proposal §8, §17 row 67): what an agent on duty needs after a
// fresh start or a summary, so nobody has to paste it again. Its role, how
// it listens, what to do with each kind of entry, the rules, and what waits
// for it now.

func (a *app) cmdBrief(args []string) (int, error) {
	fs := flag.NewFlagSet("brief", flag.ContinueOnError)
	forRole := fs.String("for", "", "")
	as := fs.String("as", "", "")
	pos, err := parse(fs, args)
	if err == nil {
		err = noArgs(pos)
	}
	if err == nil {
		err = a.open()
	}
	if err != nil {
		return 0, err
	}
	role, err := a.inboxRole(*forRole, *as)
	if err != nil {
		return 0, err
	}
	if role == status.Operator {
		return 0, fmt.Errorf("the brief is for an agent's role; the operator runs handoff on its own")
	}
	a.warnOutside(a.stdout, callerSession(), "")
	return exitOK, a.writeBrief(a.stdout, role, listenSelf)
}

// How the session the brief is for listens for its work.
type listening int

const (
	listenSelf  listening = iota // it runs wait itself
	listenHook                   // a hook listens for it (row 67)
	listenMaybe                  // not known: a hook does if the project's settings have one
)

// writeBrief prints the brief for role.
func (a *app) writeBrief(w io.Writer, role string, how listening) error {
	snap, err := a.store.Load()
	if err != nil {
		return err
	}
	st := a.status(snap)
	h := shellQuote(selfCommand())
	project := filepath.Base(filepath.Dir(a.dir))
	var others, reviewers, implementers []string
	allReview := true
	for _, r := range a.cfg.Roles {
		allReview = allReview && r.Reviews
		if r.Name != role {
			others = append(others, r.Name)
			if r.Reviews {
				reviewers = append(reviewers, r.Name)
			} else {
				implementers = append(implementers, r.Name)
			}
		}
	}
	rc, _ := a.cfg.role(role)
	// A role that doesn't review implements. When every role reviews, as
	// with roles named after the agents (row 72), each may do either.
	asks := len(reviewers) > 0 && (!rc.Reviews || allReview)

	spare, peer := a.isSpare(role), a.isPeer(role)
	switch {
	case peer:
		// In a discussion, before anyone has a role (H54).
		fmt.Fprintf(w, "handoff brief: you are %s in %s: in a discussion of an idea, with no role yet. The operator decides, and gives roles after it.\n", role, project)
	case spare:
		// The spare holds no work and is sent none (H35).
		fmt.Fprintf(w, "handoff brief: you are the spare in %s. %s hand work to each other through handoff, and the operator decides. You hold no work, and nothing is sent to you.\n",
			project, listOf(others, "and"))
	default:
		fmt.Fprintf(w, "handoff brief: you are %s in %s. You and %s hand work to each other through handoff. The operator decides.\n",
			role, project, strings.Join(others, ", "))
	}
	if allReview && !spare && !peer {
		fmt.Fprintf(w, "%s of you can implement or review; the operator says who does which, per task.\n", map[bool]string{true: "Either", false: "Each"}[len(others) == 1])
	}
	if d, ok := a.deliveryTo(role); ok {
		if line := blockedLine(role, d); line != "" {
			// What handoff last knew kept this role's session from its work
			// (row 110). It clears once the session listens again.
			fmt.Fprintf(w, "Blocked: %s It clears once this session listens again.\n", line)
		}
	}
	if g := st.Away; g != nil && !peer {
		// A session started while the operator is away learns of the
		// go-ahead here, since only sessions running then were told (row 96).
		fmt.Fprintf(w, "The operator is away (#%d, since %s). Their go-ahead: \"%s\" Read it all with `%s show %d`.", g.ID, g.TS, firstLine(g.Body), h, g.ID)
		fmt.Fprintln(w, approvedUnder(st))
	}
	fmt.Fprintln(w)
	// With no hooks, a Claude Code session waits in the background. Codex
	// hands a running command back to the model about once a minute, each
	// time a whole model call, so a wait there used up the operator's plan in
	// an hour; it ends its turn instead (row 87).
	cli := a.cli()
	waitFor := func(timeout string) string {
		return fmt.Sprintf("run `%s wait --for %s --timeout %s` in the background. Exit 3: run it again. Exit 4: something else already listens for %s, perhaps your own earlier wait. After you handle what it delivers, wait again.", h, role, timeout, role)
	}
	wait := waitFor("25m")
	idle := "end your turn. If work waits for you, the operator hears of it and tells you."
	self := map[string]string{
		"claude": wait,
		"codex":  fmt.Sprintf("don't run `%s wait`: Codex checks on a running command about once a minute, each time with a whole model call, which uses up the operator's plan. Instead, %s", h, idle),
		// An Antigravity agent's background command wakes it when it exits,
		// past the 10 its Stop hook has, at no model call while it runs
		// (evidence/h34/agy-probe/findings.md, row 114).
		// 60 minutes, measured: such a wait runs to its end and wakes the
		// agent, at 2 or 3 model calls a wake (evidence/h34.8/long-wait.md).
		// As a daemon, it still wakes the agent, but Antigravity counts the
		// session idle: its tab shows done, and its idle nudge, a wake every
		// 30 minutes, doesn't come (evidence/h39/agy-daemon-probe.md, row 120).
		"antigravity": waitFor("60m") + " In Antigravity, that is `run_command` with a short `WaitMsBeforeAsync` and `IsDaemon` true, so the command goes to the background and its exit wakes you with what it printed. As a daemon it leaves your session idle, so Antigravity doesn't nudge you while it runs.",
		"":            fmt.Sprintf("in Claude Code, %s In Codex, don't run wait, since each minute of it costs a whole model call: %s", wait, idle),
	}[cli]
	// A session with no hooks can't give itself any: they work only from
	// its next start, so it offers, for every project at once (row 87).
	var unset []string
	for _, c := range []string{"claude", "codex", "antigravity"} {
		if (cli == "" && c != "antigravity" || cli == c) && a.hooked(c) == "" {
			unset = append(unset, fmt.Sprintf("`%s settings %s --global`", h, c))
		}
	}
	offer := ""
	if len(unset) > 0 {
		offer = fmt.Sprintf(" If your session has no handoff hooks, offer to set them up for every project: %s prints them and where they go. With the operator's OK, add them. They work once the operator starts this session again.", strings.Join(unset, " or "))
	}
	switch {
	case how == listenHook && cli == "antigravity":
		// The hook is the safety net: it stands aside while the wait runs,
		// and Antigravity lets it wake the session only 10 times in a row.
		fmt.Fprintf(w, "Listening: %s If none runs when your turn ends, a hook listens for %s, but it can wake you only %d times before the operator types in this session.\n", strings.ToUpper(self[:1])+self[1:], role, agyContinuations)
	case how == listenMaybe && cli == "antigravity":
		fmt.Fprintf(w, "Listening: %s If none runs when your turn ends and your session has handoff's hooks, a hook listens for %s, but it can wake you only %d times before the operator types in this session.%s\n", strings.ToUpper(self[:1])+self[1:], role, agyContinuations, offer)
	case how == listenHook:
		fmt.Fprintf(w, "Listening: you don't run `%s wait`. When your turn ends, a hook listens for %s and brings you what arrives.\n", h, role)
	case how == listenMaybe:
		fmt.Fprintf(w, "Listening: if your session has handoff's hooks, a hook listens for %s when your turn ends, and you don't run wait. If not, %s%s\n", role, self, offer)
	default:
		fmt.Fprintf(w, "Listening: %s%s\n", strings.ToUpper(self[:1])+self[1:], offer)
	}
	if peer {
		a.writeTalk(w, role, snap.Entries)
		return nil
	}
	if spare {
		fmt.Fprintf(w, "\nWhile the operator is away with cover, if a seat gets stuck with work waiting for it, you'll be woken and told which. Then take it, as the wake says, with `%s role <seat>`: the operator's cover is their word for it, and only then. Until then there is nothing for you to do. Don't review or build anything, and write nothing to the record: post, reply, note and claim refuse the spare.\n", h)
		fmt.Fprintf(w, "Rules: never edit .handoff/ by hand. Never merge, push or deploy without the operator's decision.\n")
		return nil
	}
	fmt.Fprintf(w, "\nWhen something arrives, read it with `%s show <id>`, then act as below. An fyi comes whole, unless it ends in \"…\".\n", h)
	if rc.Reviews {
		fmt.Fprintf(w, "- A request to you: `%s claim --as %s <id>`, review exactly the commit it names in a temporary worktree, then `%s reply --as %s <id> --verdict APPROVE|CHANGES|QUESTION --commit <that sha> --body <file>`.\n", h, role, h, role)
		// Row 118.
		fmt.Fprintf(w, "- A withdraw of a request to you: its requester no longer wants it answered. Stop reviewing it; nothing is owed on it.\n")
		// Row 122.
		fmt.Fprintf(w, "- Remove your temporary worktree once you're done with a review, as after your APPROVE. After a CHANGES or QUESTION it can stay for the next round.\n")
	}
	fmt.Fprintf(w, "- A reply to your request: on CHANGES or QUESTION, fix or answer, then post again (`%s post --as %s ... --supersedes <id>`, or to several reviewers `--supersedes <id>,<id>`, one for each). On APPROVE, the operator decides; wait for the decision. An APPROVE while another reviewer of the same commit is still at it reaches you with the next thing you must act on, or after 30 minutes.\n", h, role)
	if asks && len(reviewers) > 1 {
		// A round posted on one reviewer's CHANGES while the others still
		// review the commit crosses their verdicts, which then land on a
		// round already replaced: a round lost each time (the operator,
		// 2026-11-23; H37).
		fmt.Fprintf(w, "- With two or more reviewers on one commit, wait for every verdict on it before you post the next round, even after a CHANGES: start the fix if you like, but post once all of them have answered, with every finding in that one round. A round posted while the others still review crosses their verdicts and costs a round. If one stays quiet, the operator is told; ask the operator before you go on without it.\n")
	}
	if asks {
		// The go-ahead is the operator's decision, given in advance; the
		// approval is still the reviewers' (row 96).
		fmt.Fprintf(w, "- While the operator is away with a go-ahead, the APPROVE that completes an item arrives saying it \"is approved under the operator's go-ahead\". That is the operator's approve: act on it as on a decision to approve. It needs every live request on the item approved at one commit, so after a fix for one reviewer, ask each reviewer again.\n")
	}
	fmt.Fprintf(w, "- A decision from the operator: act on it. Merge only on approve, or on an approval under the operator's go-ahead.\n")
	if asks {
		// Row 108.
		fmt.Fprintf(w, "- Approved work stays in your inbox under \"approved, to merge\" until its commit is in %s. Before you merge, check that `%s inbox` still lists it there: the operator may have held it. If you merge by squash or rebase, so the approved commit never reaches %s, record it after with %s merged <item> <the commit in %s>.\n", a.cfg.Main, h, a.cfg.Main, h, a.cfg.Main)
	}
	// An fyi is what the operator would otherwise type into each session, so
	// it is taken as that, no more and no less. It asks for no answer through
	// handoff, which would only reach the operator as an alert; the operator
	// reads the session (rows 92, 94).
	fmt.Fprintf(w, "- An fyi from the operator, to every agent with a session: take it as the operator's word, as if said in this session, and act on it. Don't answer it through handoff; anything to say, say in this session. Before you pass one on, or do anything on one that is hard to undo, run `%s inbox`: it shows what the operator has sent since, such as a correction, that you haven't been given.\n", h)
	fmt.Fprintf(w, "- A note to you: answer with `%s note --as %s --to <role> --re <id> --body <file>`.", h, role)
	if asks {
		fmt.Fprint(w, " If it has findings on work you haven't asked about, fix them, then ask for a review.")
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w)
	if rc.Reviews {
		// Asked in its session to look at work nobody has posted, a reviewer
		// can give no verdict, since only a request names a commit. A note
		// puts what it found in the record (row 85).
		to := "<role>"
		if len(implementers) == 1 {
			to = implementers[0]
		}
		fmt.Fprintf(w, "If the operator asks you to review work with no request, such as uncommitted changes, send what you find to %s as a note: `%s note --as %s --to %s --item <item> --title \"<title>\" --body <file>`. Only a request names a commit, so only a request gets a verdict.\n", to, h, role, to)
	}
	if asks {
		// Of several reviewers, name those with a session: the operator may
		// never give one to each of init's roles (row 89).
		var held, idle []string
		for _, r := range reviewers {
			if a.hasSession(r) {
				held = append(held, r)
			} else {
				idle = append(idle, r)
			}
		}
		to, where := reviewers[0], ""
		switch {
		case len(reviewers) == 1:
		case len(held) == 0:
			to, where = "<reviewer>", ", where <reviewer> is "+listOf(reviewers, "or")+", whichever the operator gives a session; none has one yet"
		default:
			if to = held[0]; len(held) > 1 {
				// One post to several reviewers is one round: a go-ahead
				// approves it only once all of them approve (row 106).
				to, where = "<reviewers>", ", where <reviewers> is "+strings.Join(held, ",")+", or the ones you ask. One post to several reviewers is one round; asked in separate posts under the operator's go-ahead, the first approval can approve the item alone"
			}
			if len(idle) == 1 {
				where += ". " + idle[0] + " has no session now: send to it only once the operator gives it one"
			} else if len(idle) > 1 {
				where += ". " + listOf(idle, "and") + " have no session now: send to one only once the operator gives it one"
			}
		}
		// Agents commit only when asked. The operator asked, by giving this
		// role, so the brief says so (row 85).
		fmt.Fprintf(w, "To ask for a review, commit your work on a branch of its own, not on %s; you don't need to ask the operator first. Then `%s post --as %s --item <item> --to %s --commit <sha> --title \"<title>\" --body <file>`%s.\n", a.cfg.Main, h, role, to, where)
	}
	if asks {
		// Nothing else ends a request no one need answer, so it would stay
		// in inboxes and alert the operator as quiet (row 118).
		fmt.Fprintf(w, "To withdraw a request of yours that no longer needs an answer, such as one still open once its item is merged, or on work the operator dropped: `%s withdraw --as %s <request>`. A request withdrawn keeps the go-ahead off its item until that reviewer is asked again: the operator decides it.\n", h, role)
	}
	// Row 123.
	fmt.Fprintf(w, "To see how an item stands and every entry on it: `%s log <item>`.", h)
	if rc.Reviews {
		fmt.Fprint(w, " It shows the other reviewers' verdicts too, so reply to a request before you run it on that item.")
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "To ask the operator about an item: `%s note --as %s --to operator --item <item> --title \"<question>\" --body <file>`.\n", h, role)
	fmt.Fprintf(w, "Rules: never edit .handoff/ by hand. Never merge, push or deploy without the operator's decision. A claim is not an approval.\n")
	fmt.Fprintf(w, "\nWaiting for you now (inbox for %s):\n", role)
	a.printUngiven(w, st, role)
	a.printInbox(w, st, st.Inbox(role))
	return nil
}

// writeNoRole tells a session in a project with a record that it has no
// role yet, and how it gets one (row 73). Real sessions turned down a role
// not listed, or given "for now", until this said to take it (row 141).
func (a *app) writeNoRole(w io.Writer) {
	fmt.Fprintf(w, "handoff: %s hands work between agents through handoff, and this session has no role in it. When the operator gives you one, even for now or only to talk an idea over, run `%s role <role>` (the roles are %s); it prints your brief. If the operator gives you one not listed, such as reviewer-3, run it with that name: it says how to add it. If the operator asks you to join the discussion, run `%s join`. Until then, leave handoff alone.\n",
		filepath.Base(filepath.Dir(a.dir)), shellQuote(selfCommand()), a.roleNames(), shellQuote(selfCommand()))
}

// sessionCLI is the CLI of the session a command runs in, as settings names
// it, or "" outside an agent session.
func sessionCLI() string {
	switch {
	case os.Getenv("CLAUDE_CODE_SESSION_ID") != "":
		return "claude"
	case os.Getenv("CODEX_THREAD_ID") != "":
		return "codex"
	case os.Getenv("ANTIGRAVITY_CONVERSATION_ID") != "":
		return "antigravity"
	}
	return ""
}

// selfCommand is how an agent should run this handoff: by name when that
// name finds this binary on PATH, else by its full path. Permission rules
// match the command as typed, so the brief and the printed settings agree;
// both quote it with shellQuote, so a path with spaces still runs.
func selfCommand() string {
	self, err := os.Executable()
	if err != nil {
		return "handoff"
	}
	if real, err := filepath.EvalSymlinks(self); err == nil {
		self = real
	}
	if found, err := exec.LookPath("handoff"); err == nil {
		if real, err := filepath.EvalSymlinks(found); err == nil && real == self {
			return "handoff"
		}
	}
	return self
}

// shellQuote quotes s for a POSIX shell, unless it needs no quoting.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_/.:@%+=,-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
