#!/usr/bin/env bash
# يشغّل ريمو جوه Codespaces. المفاتيح تتحط كـ Codespaces secrets:
#   SUPABASE_URL, SUPABASE_SERVICE_ROLE_KEY
set -euo pipefail

cd "$(dirname "$0")/../remo"

: "${SUPABASE_URL:?لازم SUPABASE_URL (Codespaces secret)}"
: "${SUPABASE_SERVICE_ROLE_KEY:?لازم SUPABASE_SERVICE_ROLE_KEY (Codespaces secret)}"
: "${REMO_ALLOWED_USERS:?لازم REMO_ALLOWED_USERS: id المستخدمين المسموح لهم (Codespaces secret). من غيره ريمو مش بينفذ حاجة}"

export REMO_ID="${REMO_ID:-remo-$(hostname)}"
export REMO_RUNNERS="${REMO_RUNNERS:-cloud}"

echo "ريمو بيبدأ · id=$REMO_ID · runners=$REMO_RUNNERS"
export LLM_VISION="${LLM_VISION:-1}"
export LLM_VISION_MODEL="${LLM_VISION_MODEL:-@cf/meta/llama-3.2-11b-vision-instruct}"
exec go run ./cmd/remo
