# What to build next, and what to leave out (H47)

The operator, in chat, 2026-12-21: "also implement the other nice to have ideas if agreed by the others. or deliberate about it. make it a simple and useful tool to use by both human, and agents".

This goes back over what `H42_FIELD_NOTES.md` put under "Not now". The test for each idea: does it save the operator or an agent real work, without a new command, a new thing to keep up to date, or a new rule to learn?

## Build

Three items, in this order, each with its own branch and review. Both reviewers agreed on all three, and on adding nothing from the table below (`handoff` #1036, #1037). What follows has their corrections.

### 1. `handoff` shows what is in review (H48)

**The fault.** Mid-review, the operator runs `handoff` and reads "Nothing needs your decision." It's true, and it doesn't say what is going on. All three agents' notes ask for this in some form.

**The change.** One line for each piece of work in review, after what needs a decision:

```
Nothing needs your decision.

in review:
  H45: CHANGES from reviewer; waits for implementer and reviewer-2 (last activity 4 min ago)
  H46: waits for reviewer and reviewer-2 (last activity 12 min ago)
```

- **Who is waited for** is what `handoff log` says, from the same code: the reviewers still to answer, and the requester who owes a response. So the two can't disagree. A round that is incomplete or broken is listed too, and says so.
- **One answer about whether the operator must act.** With no go-ahead, an APPROVE asks the operator at once, as now. Under a go-ahead, an APPROVE that only waits for the rest of the review isn't shown as needing a decision: it is in the line above, and the operator can still decide it with `handoff decide <item>`. This is the rule the notifications already follow.
- **Nothing hides a review.** The section shows even when something else needs a decision. An item is left out only when all that is live on it waits for the operator now. A question to the operator on the same item doesn't hide its review.
- It never says an agent is "working", which handoff can't know. "Last activity" is the last entry on the work in the record.
- With nothing in review, the section is left out. An agent has `inbox` and `handoff log <item>` as before.

### 2. `handoff back` says what became of each approval (H49)

**The fault.** It lists what was approved while the operator was away, but not whether it was merged. That is the first thing to ask on coming back.

**The change.** The same list, one line for each approved commit, not each item: one item can be approved twice in one absence, with the first in main and the second held.

```
approved while you were away:
  H44 @ 91566e3 (#1002, #1003): in main
  H45 @ 62ff39d (#1026, #1027): not in main yet
  W7 @ 1a2b3c4 (#40): recorded by implementer as merged, as 5d6e7f8
  W8 @ 9a8b7c6 (#52): held by you (#55)
```

- Work held is never "not in main yet". If its commit is in main all the same, the line says both.
- Work recorded with `handoff merged` says so, on the requester's word, apart from what git confirms.
- "main" is the branch in the project's config, as this clone has it. It says nothing of what is pushed or deployed.
- If git can't tell, the line says so. Git is asked after the go-ahead has ended, so its failure can't stop or undo `back`.

### 3. Help for people first (H50)

**The fault.** `handoff help` lists 22 commands in one run. The operator types five of them, `handoff`, `decide`, `fyi`, `away` and `back`, with `init` once for each project. It also prints to stderr, so `handoff help | less` shows an empty page.

**The change.**

- Two groups, "For you, the operator" and "For agents", in that order. `show` and `log` are in the first, since they answer the operator's questions too.
- Help that was asked for goes to stdout: `help`, `-h`, `--help`, and each command's own, such as `inbox --help`. After a mistake, usage still goes to stderr.
- The README's list of commands gains `log` and `merged`, which it lacks.
- No command, flag or other form of help is added.

## Leave out

| Idea | Why |
|---|---|
| Standing rules in the brief | The operator would have to mark them and later drop them. `CLAUDE.md` and `AGENTS.md` hold standing rules, and every session reads them |
| Progress notes with a time to check back | Agents would have to keep them true. "Last activity" in 1 costs nobody anything. If that turns out too little, look again |
| Tell reviewers when work reaches main | A model call for each reviewer on each merge, with nothing to do. `handoff log <item>` says it, and the brief says when to remove a worktree |
| Answers to an fyi in one place | The operator talks to each session directly, and the brief keeps answers there on purpose (rows 92, 94) |
| Sealed verdicts | It would hide a blocker from the other reviewer until they finish. The brief already says to reply before reading `log` |
| Reserving test ports | Not handoff's job. The project's own guide can give each seat a range, or say how to take turns where a suite's ports are fixed |
| Findings tracked across rounds, debate threads, a list of deferred ideas | Each is something more to keep up to date. A round's body and `handoff log` do it today |
| Shelving an item that has only notes | Nothing waits on such an item, unless a note asks the operator something. Then it waits for that answer, which `handoff` asks for and `log` shows |

## Separately

H46 is a bug, not an idea: a go-ahead can approve an item that the inbox then won't clear to merge. It has its own review.

## What APPROVE means

Build the three as written, each reviewed as its own item. No command goes: neither reviewer found one to remove.
