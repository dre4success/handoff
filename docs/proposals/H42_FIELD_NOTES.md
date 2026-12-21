# H42: what to build from the field notes

Three agents on another project wrote down what handoff costs them, on 2026-12-20 (`improvements/`, untracked). The operator asked us to weigh the notes up: do they make sense, and are they worth doing? (#974)

This is the implementer's answer. No code. Each claim below was checked against the code and that project's record (`evidence/h42/measure.md`).

## The tests an idea has to pass

- It fixes something that happened, not something that might.
- The operator learns no new command for it.
- It doesn't wake a session just to inform it. Every wake is a model call with the session's whole context.
- handoff still doesn't read messages, judge work or assign it.

## Build: three items, in this order

### 1. The brief's approved list (H43)

**The fault.** The brief quotes the newest go-ahead, then lists everything approved since the first of an unbroken run of them. On that project it lists 54 items; 2 were approved under the one quoted. Our own brief does it today: it says H41 was approved under #974, and it was #964.

**The change.** List the items approved under the go-ahead quoted, then a count: "52 more since 2026-12-01, under earlier ones." The count is of items, not of requests, so a round to two reviewers counts once. With none under the one quoted, it says so: "Nothing approved under it yet; 1 item since 2026-12-02, under an earlier one." `handoff back` keeps its full list, since it reports the whole time away, and says "approved while you were away" where today it credits them all to the latest go-ahead.

**With it, one line in the reviewer's brief:** remove your temporary worktree once you're done with the review, as after your APPROVE. A CHANGES may bring another round, so it can stay for that. This is most of what "tell reviewers when work reaches main" was for.

### 2. `handoff log <item>` (H44)

**The fault.** Nothing shows one item's history. A reviewer ran `handoff show` over 60 ids to find seven notes. The spec promised this (`thread W31`, §6) and it was never built.

**The change.** A read-only command for any role, or none:

- First, the state. While requests are live, each one, grouped by requester and commit, with its id, round, reviewer and verdict. A request superseded by a later round is history, not state.
- Whether the work is approved is a line of its own, since an APPROVE is a verdict and not an approval. If something keeps the go-ahead off the item, it says what: approvals at different commits, a round that is incomplete or broken, or a request withdrawn and not asked again.
- With nothing live, the latest outcome and the exact commit it is about: in main, not in main yet, recorded as merged by a squash or rebase, held, denied, withdrawn, or git can't tell.
- A question to the operator still waiting on the item, if there is one. A note to the operator waits for a decision even on an item with no request.
- For an item never sent for review: "no review request recorded". It doesn't say there is no commit, which the record can't know.
- Then every entry on the item, one line each, oldest first, with its time. Entries past a break in the record are marked unverified, as `show` does.

It is for agents, so they can answer the operator from it, and so a reviewer can see whether work reached main. It needs the item's name, so it is not an overview of all the work. A reviewer who runs it before replying sees another reviewer's verdict on the same round, as `show` allows today; the brief will say to reply first.

### 3. The operator's latest word (H45)

**The fault.** An fyi reaches a session only when its turn ends. A go-ahead meant for another project was corrected 40 seconds later. One seat still passed it on with `handoff note`, 3 min 43 s after the correction was in the record.

**The change, in three parts:**

- **A look before acting.** `handoff inbox` also shows what the operator has sent this session that it hasn't been given yet. The brief says to run it before relaying an fyi, or doing anything on one that is hard to undo, as it already says to before a merge. Run before that note, it would have shown the correction. `inbox --quiet` stays as it is.
- **A reminder in passing.** `show`, `log`, `post`, `claim`, `reply`, `note`, `withdraw` and `merged` print the same. It never refuses. On a command that writes, it comes too late for that write and helps only with what the agent does next.
- **Whole fyis.** An fyi is delivered whole, up to a limit, where today it is cut at 80 characters. Of that project's 83 fyis, 69 were longer. The hook tells an agent to `handoff show` every entry, however short; it will say so only for those cut.

The cursor never moves for any of this, so the listener still delivers each one. What is shown follows the listener's own rule for sessions, so a new session isn't warned about an fyi sent to an earlier one.

**What it can't do.** It can't stop a command sent without looking first. With fyis whole, an agent woken by one may never run `show`, so its first command can be the wrong `note`. We chose that over refusing the write: an agent refused could get past it only by ending its turn, for the listener to deliver, or by moving the cursor past entries it was never given.

Holding every fyi for a minute was the other option. It would delay all of them and still miss the second case in the notes, corrected after 3 minutes.

## Not now

| Idea | Why |
|---|---|
| Wake reviewers when work reaches main | A model call for each reviewer on each merge, with nothing to do. `log` answers it when asked |
| An overview of all work in review, when the operator runs `handoff` | The best of these, and first in line after the three. Today it says only "Nothing needs your decision." mid-review. It could say who is waited for, from the state `log` works out, with no new command |
| `handoff log --since <id>`, across items | It was for finding a correction after an fyi. `inbox` will show that |
| Standing rules in the brief | A real gap, but the operator would have to mark and drop rules. A project's `CLAUDE.md` or `AGENTS.md` already does this, and every session reads it |
| Progress notes with a time to check back | Agents would have to keep them true, and a stale one raises another alert. See whether `log`, then the overview, are enough first |
| A morning briefing | `handoff back` says what was approved. What is live, and what it means, is an agent's to say |
| Reserving test ports | Not handoff's job. A fixed range for each seat, in the project's own guide, ends it |
| Answers to an fyi in one place | The brief sends answers to the session on purpose (rows 92, 94) |
| Shelving an item with only notes | Unless a note asks the operator something, nothing waits on it, and that question already has its own answer. `log` shows both |
| Debate threads, findings tracked across rounds, sealed verdicts, a list of deferred ideas | Each adds state for everyone to keep. Notes and a file in the project do these today |

## How it goes from here

Each of the three is its own item, branch and review. Nothing is pushed or released under this go-ahead: it asked for a judgement, so a release waits for the operator.

`improvements/` stays untracked. This repository is public and the notes describe another project, so publishing them is the operator's choice.
