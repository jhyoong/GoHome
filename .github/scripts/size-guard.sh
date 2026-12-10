#!/usr/bin/env bash
# Fails when any binary given as an argument is larger than the size limit.
# Used by the CI and release workflows.
set -euo pipefail

limit_kb=22528 # 22 MB

status=0
for f in "$@"; do
  size=$(( $(wc -c < "$f") / 1024 ))
  echo "$f size=${size}KB (limit ${limit_kb}KB)"
  if [ "$size" -gt "$limit_kb" ]; then
    echo "binary too large: $f ${size}KB > ${limit_kb}KB"
    status=1
  fi
done
exit "$status"
