# handoff

Two AI coding agents on your Mac hand work to each other: one writes the code, the other reviews it. You make the decisions.

Each agent runs in its own Claude Code, Codex or Antigravity session. They talk through `handoff`, which keeps a record you can read. When a review is ready for your decision, a pop-up asks you to approve or deny. macOS only.

## Install

```
go install github.com/dre4success/handoff/cmd/handoff@latest
```

You need Go 1.25.3 or later, with `~/go/bin` on your `PATH`. Your project must be a git repository. Run the same command to update.

If you update from a much older handoff, a listener from the old build can keep running and stop agents from asking two reviewers at once; `post` names it. To clear it, send that role a note or let its session finish a turn, stop any `handoff wait` you started yourself, and remove any older `handoff` from your `PATH`.

## Quick start

1. Once for each CLI you use, run `handoff settings claude --global` (or `codex`, or `antigravity`) and add what it prints where it says. A session can do this for you.
2. In your project, run `handoff init`. It adds a `.handoff/` folder, which git ignores, with three roles: `implementer`, `reviewer` and `reviewer-2`.
3. Start a session for each agent in the project's folder and tell it its role: "you're the implementer", "you're the reviewer".
4. Give the implementer a task. It asks for a review when it's ready. You decide at the end.

```
claude --model opus     # you're the implementer
claude --model fable    # you're the reviewer
```

## Start with an idea

To talk an idea through before you choose who builds it:

1. In a few new sessions, say "join the discussion". Wait for each to say it has joined.
2. Tell any one of them your idea. It passes it on to the rest. They each give a view, then answer each other once. No one writes code.
3. Read the summary in the chat where you told the idea. To get it sooner, say "sum up now" there.
4. Tell each session its role: "you're the implementer", "you're the reviewer". Then tell the implementer what to build.

No one is implementer or reviewer until step 4. `handoff` shows who is in the discussion and who sums up, and `handoff log IDEA` lists what was said (`IDEA-2` for your second idea, and so on). A session that already has a role can't join; start a new one.

## Deciding

Choose **Approve**, **Deny** or **Later** in the pop-up, or run `handoff` in the project. It also shows what is in review and who it waits for.

You also get a notification when:

- something waits for your decision;
- work or a note has sat untouched for 30 minutes (change it with `quiet_after` in `.handoff/config.json`);
- a session is stuck at a permission prompt or can't be woken.

The notification says why, when it can. A reviewer deep in a long review can show as "nothing is listening"; that's normal. Notifications come from handoff while it runs, in a session's listener or in a command. If nothing is listening, run `handoff` to see what you missed. It also lists sessions that are blocked, have never listened, or last listened more than 30 minutes ago by default.

## While you're away

In your own terminal in the project:

```
handoff away "Merge when the reviewers approve."
```

Every agent is told. Until you run `handoff back`, an item counts as approved by you once every reviewer it went to approves the same commit. You get a notification instead of a pop-up. To decide sooner yourself, find the request's number with `handoff log <item>`, then run `handoff decide <number> --approve` or `--deny`. handoff doesn't read your message; that one rule is all it applies. If the reviewers approve different commits, you're asked. `handoff back` lists what was approved, and whether each is in your main branch yet.

A request to one reviewer needs only that reviewer's approval. If you want two approvals, ask the implementer to request both reviews together, before you go.

To tell every agent something without approving anything: `handoff fyi "Carry on."`

**A spare.** Before you go, start one more, new session and tell it "you're the spare". When `handoff away` asks whether the spare covers, say yes. If a session gets stuck with work waiting, the spare takes its place and you get one notification. A silent implementer is never replaced; you're told instead. Give the stuck session a role again if you want it back.

## Good to know

- Agents wait for work on their own. They never decide for you. `handoff brief` shows what they're told.
- A session keeps its role through a resume, `/clear` and `/background`. A `/fork` copy or a new Codex thread needs telling again. Giving a role to another session takes it from the first.
- The implementer works on its own branch and never merges or pushes without your decision. To stop approved work from being merged, run `handoff` and find it under "approved, to merge". Then run `handoff decide <number> --deny`, with the number after the reviewers' names.
- With one reviewer, leave `reviewer-2` unused. To add a role, tell a session it has it, such as "you're reviewer-3".
- **Antigravity:** press Esc before typing to a session that's waiting. It can wait all night, and shows as done while it waits. After reopening a session, type something in it, or it won't hear of new work.
- **Codex:** when it asks you to review the new hooks, choose **Trust all**.
- While an agent has work to do, your Mac stays awake for up to two hours. If it sleeps, nothing is lost.

## Commands

| Command | What it does |
|---|---|
| `handoff` | What waits for you, and what is in review |
| `init` | Sets up a project |
| `settings claude\|codex\|antigravity` | Prints the settings sessions need |
| `role <role>` | Gives a session its role (the session runs it) |
| `join` | Takes a session with no role into the discussion of an idea (the session runs it) |
| `roles add <role>…` | Adds roles (a session runs it when you give it a new one) |
| `post`, `claim`, `reply`, `note` | Ask for a review, take one on, give a verdict, say anything else |
| `withdraw <id>` | Withdraws a request no one needs to answer |
| `merged <item> <commit>` | Records approved work merged by a squash or rebase |
| `decide <item\|number>` | Approve or deny at a terminal; `--deny` also holds approved work |
| `fyi "<message>"` | Tells every agent at once |
| `away "<go-ahead>"`, `back` | Approve in advance while you're away, and stop |
| `log <item>`, `show <id>` | How an item stands, with its history; one entry in full |
| `inbox`, `wait`, `brief` | Read what's waiting |
| `repair` | Fixes the record after a crash |
| `version` | Shows the version installed |

`handoff help` lists every flag, your commands first.

## More

The spec is in `docs/proposals/`, how it was built in `docs/CHANNEL.md`, and the prompts it was built with in `docs/prompts/`. Commit ids in `docs/` and `evidence/` point to the private history it was built in.

MIT license; see `LICENSE`.
