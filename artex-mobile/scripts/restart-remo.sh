#!/usr/bin/env bash
# يوقف أي ريمو شغال ويشغّله من جديد في الخلفية (اللوج في /tmp/remo.log)
pkill -f "go run ./cmd/remo" 2>/dev/null; pkill -f "go-build.*/remo" 2>/dev/null; sleep 1
cd "$(dirname "$0")/../.."
nohup bash artex-mobile/scripts/codespaces-boot.sh > /tmp/remo.log 2>&1 &
sleep 20; tail -5 /tmp/remo.log
