#!/bin/zsh
in=$(cat)
if [ ! -f <scratch>/slowstop.first ]; then
  touch <scratch>/slowstop.first
  print -r -- "$(date -u +%H:%M:%S) Stop 1 begins, holding 30 s; fullyIdle=$(print -r -- $in | python3 -c 'import sys,json;print(json.load(sys.stdin).get("fullyIdle"))')" >> <scratch>/slowstop.log
  sleep 30
  print -r -- "$(date -u +%H:%M:%S) Stop 1 returns {}" >> <scratch>/slowstop.log
else
  print -r -- "$(date -u +%H:%M:%S) a later Stop" >> <scratch>/slowstop.log
fi
echo '{}'
