#!/usr/bin/env bash
# يشغّل ريمو في الخلفية منفصل عن العملية اللي نادته (عشان ما يموتش لما postStartCommand يخلص).
# لو ريمو شغال بالفعل مش بيعمل حاجة. اللوج: ~/remo.log
# عملية postStartCommand بتتقتل بعد ما تخلص، فبنزرع كمان خطاف في ~/.bashrc: أول طرفية تتفتح (وكل Codespace بيفتح واحدة) بتشغّل ريمو لو مش شغال.
MARK="# artex-remo-autostart"
if ! grep -q "$MARK" "$HOME/.bashrc" 2>/dev/null; then
  printf '%s\n' "$MARK" '[[ $- == *i* ]] && [ -f /workspaces/ARTEX-Mobile/artex-mobile/scripts/start-remo-bg.sh ] && (bash /workspaces/ARTEX-Mobile/artex-mobile/scripts/start-remo-bg.sh >/dev/null 2>&1 &)' >> "$HOME/.bashrc"
fi
if pgrep -f "go run ./cmd/remo" >/dev/null 2>&1; then echo "remo already running"; exit 0; fi
cd "$(dirname "$0")/../.." || exit 1
setsid nohup bash artex-mobile/scripts/codespaces-boot.sh > "$HOME/remo.log" 2>&1 < /dev/null &
disown 2>/dev/null || true
echo "remo started"
