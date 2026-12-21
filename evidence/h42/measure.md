# H42: the field notes' claims, measured

Run by the implementer, 2026-12-21, at `main` @ `e96bda1` (v0.1.8), read-only, on copies of two records: the project the notes come from (3,274 entries, 2026-11-08 to 2026-12-21) and this one (977 entries). That project's words and names are left out, since this repository is public.

| Claim | How it was checked | Result |
|---|---|---|
| The brief's approved list spans several go-aheads | A small program over `internal/status`: the items in `ApprovedSince(AwaySince.ID)`, as `brief.go:105` lists them, and those whose `GoAhead` is `Away` | **Run.** Theirs: 54 items listed, 2 under the go-ahead quoted; the list is about 2,500 characters. Ours: 1 listed (H41), 0 under the one quoted. The notes said 52 and 1, a day earlier |
| Why | `AwaySince` is set by the first `away` after a `back` (`status.go:245`); 30 `away` and 9 `back` in their record | **Run**, **Source** |
| An fyi is cut at 80 characters | `status.Summary` uses `firstLine` (`status.go:924`), and `wait` prints it | **Source.** 69 of their 83 fyis, counted once each and without those a go-ahead sends, are longer; 15 are over 400; the longest is 1,436 |
| A wrong go-ahead was corrected 40 s later, and acted on | Entries #3104 to #3114 of their record | **Run.** Go-ahead 08:38:05, correction 08:38:45, a seat's `note` acting on it 08:42:28. The seat's next note says the correction was recorded and not yet delivered to it |
| No command lists an item's entries | `handoff help`; the spec's §6 lists `thread W31` in version 1 | **Source.** Not built. Their busiest item has 68 entries |
| Reviewers hear nothing when work reaches main | `checkMerge` (`merge.go:85`) gives the approvals to the requester's inbox and the alerts | **Source.** Confirmed |
| Notes only to pass ports back and forth | Notes on the item named, between the two reviewers, that mention ports | **Run.** 8 mention them, 5 one way and 3 the other. Not read one by one, so some may say more |

Not checked: how long any of this took the agents, beyond what the entries' times show.
