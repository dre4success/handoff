#!/bin/zsh
# Post N notes to reviewer one at a time, each once the previous is handled and a wait listens again. Nobody types.
P=$1; N=$2; LOG=$3
export HANDOFF_TEST_NOTIFY=$P/notify.log
unset CLAUDE_CODE_SESSION_ID CLAUDE_PID CODEX_THREAD_ID HANDOFF_ROLE
cd $P/proj
lock=.handoff/presence/reviewer.json.lock
calls() { grep -c 'streamGenerateContent' $P/agy-D.log }
for k in $(seq 1 $N); do
  for i in $(seq 1 180); do python3 $P/locked.py $lock >/dev/null && break; sleep 1; done
  echo "$(date -u +%H:%M:%S) step $k: listener $(python3 $P/locked.py $lock); presence $(cat .handoff/presence/reviewer.json); model calls so far $(calls)" >> $LOG
  echo "probe note $k at $(date -u +%H:%M:%S)" > $P/body-$k.md
  out=$(handoff note --as implementer --to reviewer --item P1 --body $P/body-$k.md 2>&1); echo "$out" >> $LOG
  id=$(echo "$out" | sed -n 's/^posted #\([0-9]*\).*/\1/p')
  t0=$(date +%s)
  until grep -q "handled $id\$" woke.txt 2>/dev/null; do
    if [ $(( $(date +%s) - t0 )) -gt 240 ]; then echo "$(date -u +%H:%M:%S) step $k: #$id NOT HANDLED in 240 s; cursor $(cat .handoff/cursors/reviewer.json 2>/dev/null); listener $(python3 $P/locked.py $lock)" >> $LOG; exit 1; fi
    sleep 1
  done
  echo "$(date -u +%H:%M:%S) step $k: #$id handled after $(( $(date +%s) - t0 )) s; model calls $(calls)" >> $LOG
done
sleep 20
echo "$(date -u +%H:%M:%S) done; listener $(python3 $P/locked.py .handoff/presence/reviewer.json.lock); presence $(cat .handoff/presence/reviewer.json); model calls $(calls)" >> $LOG
