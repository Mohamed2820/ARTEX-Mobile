#!/usr/bin/env bash
# يشغّل ريمو في الخلفية منفصل عن العملية اللي نادته (عشان ما يموتش لما postStartCommand يخلص).
# لو ريمو شغال بالفعل مش بيعمل حاجة. اللوج: ~/remo.log
if pgrep -f "go run ./cmd/remo" >/dev/null 2>&1; then echo "remo already running"; exit 0; fi
cd "$(dirname "$0")/../.." || exit 1
setsid nohup bash artex-mobile/scripts/codespaces-boot.sh > "$HOME/remo.log" 2>&1 < /dev/null &
disown 2>/dev/null || true
echo "remo started"
