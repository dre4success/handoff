# H39 probe: Antigravity's background wait as a daemon

Run by the implementer (Claude Code, Opus 5.5) on 2026-12-01, from 21:27 to 22:18 UTC, and for round 2 from 22:40 to 22:41. The operator allowed it in chat ("yes, run it"), after the reviewers' notes #928 and #929.

**Why.** The operator asked (fyi #920 to #925) why Codex and Antigravity sessions never show done while a Claude Code one does. Antigravity counts a running background task as work. So while its `handoff wait` runs, its tab shows working, and agy nudges the idle session every 30 minutes. reviewer-2 (#929) found in agy's binary and release notes that a `run_command` with `IsDaemon` true counts for neither. The probe checks whether such a wait still wakes the agent.

- **Setup:** agy 1.5.21, model `gemini-4-neon-low`, driven through a pty by `probe/drive.py`. That is the H34 driver with the model changed, plus a line that logs each OSC 7501 status agy sends.
  - The scratch project had `handoff init --roles implementer,reviewer`, and the installed handoff v0.1.7 with the global Antigravity hooks.
  - A project hook (`probe/stophook.sh`) logged each Stop's stdin.
  - `HANDOFF_TEST_NOTIFY` pointed at a scratch file.
- **Three throwaway sessions:**
  - D: told (`probe/prompt.txt`) to take the role reviewer and run `handoff wait --for reviewer --timeout 40m` with `IsDaemon` true. Each time it finished, the agent was to log it, show what it delivered, and start it again the same way.
  - E: told (`probe/prompt2.txt`) to run its first wait with `IsDaemon` false and every later one with `IsDaemon` true. It ran with `AGY_CLI_OSC7501=on`, so agy reported its status to the pty.
  - F, for round 2: a second scratch project with no handoff record, so handoff's hooks did nothing there. Its project Stop hook (`probe/slowstop.sh`) held the first Stop for 30 s and then returned `{}`. The session was told (`probe/prompt3.txt`) to run `sleep 20` with `IsDaemon` true, and to log the time when told it finished.
- **Left out of the repository:** the agy logs, the raw pty output and the hooks' raw stdin, which hold the operator's account details and home paths. The times below come from them.
- **Removed afterwards,** in `~/.gemini/antigravity-cli/`, for the three probe conversations only:
  - `brain/<id>/`, `conversations/<id>.db` and `annotations/<id>.pbtxt`;
  - the scratch project's entry in `cache/last_conversations.json`;
  - the rows in `conversation_summaries.db`.

  `settings.json`, `history.jsonl` and `cache/conversation_metadata.json` had no probe entries. Afterwards, `brain/`, `conversations/` and `annotations/` list as before.

Each finding is marked Run (seen) or Inferred.

1. **A daemon wait wakes the agent, past 10, with no one typing. Run.**
   - Session D's 12 notes, posted one at a time by `probe/notes.sh`, were each handled 13 to 18 s after posting (`probe/q1.log`). Each delivery woke the agent, which logged it and started the next wait.
   - The timeout wakes it too. D's last wait exited 3 at 22:11:25. The agent logged `22:11:25 exit=3` and started the next wait at 22:11:36.
2. **A daemon wait isn't nudged. Run.**
   - D was idle from 21:31:44 until its wait's timeout at 22:11:25. agy's log has no model call in that time, and the pty shows no idle notice. The timeout's wake took 5 calls, from 22:11:30 to 22:11:38.
   - The control is the operator's reviewer-2 session, on the same agy 1.5.21, with today's non-daemon 60-minute wait. Its log has its last call at 21:24:04, then 2 calls at 21:54:24: the nudge, 30 minutes on.
   - An earlier session's log, on agy 1.5.20, shows a wake about every 30 minutes, alternating the wait's timeout (4 calls) and the nudge (2). That is about 6 calls an hour idle. H34.8's probe, on 1.5.14, saw no nudge in 60 minutes.
3. **Its session shows done. Run (session E's OSC 7501 statuses).**
   - The first wait, not a daemon, started at about 22:16:30. agy reported `working` from 22:16:28 until the note at 22:16:58, and nothing else.
   - The note woke the agent, which started a daemon wait. agy reported `done` at 22:17:21 while that wait listened.
   - The next note woke it again: `working` at 22:17:33, then `done` at 22:17:54 with the next daemon wait listening.
4. **Each Stop with a daemon wait says fullyIdle true, and handoff's hook stood aside. Run.**
   - D's Stops came at 21:27:55, 21:31:37 and 22:11:46, and E's at 22:17:21 and 22:17:54. Each had `fullyIdle:true` and `executionNum:0`. E's Stop during its non-daemon wait, at 22:16:41, had `fullyIdle:false`.
   - The role's presence said `"how":"wait"` throughout, and no `handoff hook listen` ran under agy.
   - Stop ran only when the session settled, not after each of the 12 wakes, as H34's probe found.
5. **The hook could hold a delivery behind it. Inferred from the code, then shown by a test.**
   - With fullyIdle true, row 110's early return no longer applies, so the hook goes on to listen. For a role the operator gave, `listen` tries for the lock for about six seconds. If the agent's wait delivers and exits in that time, the hook takes the lock and holds the turn, and the wait's message waits behind it until the next entry, for up to 23 hours (H34 probe, finding 3).
   - D's Stops came about 10 s after each wait started, with no delivery in the six seconds that followed, so the probe didn't meet it.
   - `TestH39TheHookStandsAsideAtOnceForTheAgentsWait` posts a note while the hook starts. It fails without H39's stand-aside: the hook held the turn for its full timeout. It passes with it.
   - Rounds 2 and 3 (the reviewer's #934 and #940, reviewer-2's #935): the stand-aside is for the session's own wait only. It applies while that wait holds the lock, and when it ended less than 2 s before the hook began, having delivered or timed out. A listener of another session gets the retry, so the hook still takes over from it.
6. **Closing agy ends a daemon wait. Run.** D was closed at 22:12:18 (Esc, Ctrl-C twice). Its wait (pid 36728) was gone within 2 s, and the role's lock was free.

7. **A task's message queued behind a Stop hook reaches the agent once the hook returns `{}`. Run (session F).**
   - The prompt went in at 22:40:17. The first Stop began at 22:40:25 with `fullyIdle:true` and held until 22:40:55. So `sleep 20` finished while the hook held the turn.
   - The hook returned `{}` at 22:40:55, without continuing. The agent logged `22:41:02 finished`, and its next Stop came at 22:41:05.
   - So when the hook stands aside for its own wait's delivery (finding 5), the delivery reaches the agent.

**Not tested:**
- a daemon wait longer than 40 minutes (H34.8 measured a 60-minute non-daemon one);
- a sleep of the Mac during one;
- a typed message during one (H34 found typing works during a non-daemon wait).

**What this means for H39:**
- The brief tells an Antigravity session to run its wait with `IsDaemon` true, and the Stop hook's wake says the same.
- The hook stands aside at once when a wait already listens for the role.
- The timeout stays 60 minutes. Idle then costs one wake an hour, where today it is the wake and a nudge.
- A longer timeout would need a probe across hours and a sleep (the reviewer, #928).
