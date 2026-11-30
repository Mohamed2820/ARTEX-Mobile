#!/usr/bin/env bash
# يشغّل ريمو جوه Codespaces. المفاتيح تتحط كـ Codespaces secrets:
#   SUPABASE_URL, SUPABASE_SERVICE_ROLE_KEY
set -euo pipefail

cd "$(dirname "$0")/../remo"

: "${SUPABASE_URL:?لازم SUPABASE_URL (Codespaces secret)}"
: "${SUPABASE_SERVICE_ROLE_KEY:?لازم SUPABASE_SERVICE_ROLE_KEY (Codespaces secret)}"
# الحسابين المسموح لهم (محمد). الـ id مش سر، وبيتضاف لأي قيمة في الـ secret.
REMO_DEFAULT_USERS="f441dd4b-310d-450b-bb8e-68068da27ac2,9bea393f-8c34-4069-9af4-5f9ff7c4922d"
export REMO_ALLOWED_USERS="${REMO_DEFAULT_USERS}${REMO_ALLOWED_USERS:+,$REMO_ALLOWED_USERS}"

export REMO_ID="${REMO_ID:-remo-$(hostname)}"
export REMO_RUNNERS="${REMO_RUNNERS:-cloud}"

echo "ريمو بيبدأ · id=$REMO_ID · runners=$REMO_RUNNERS"
export LLM_VISION="${LLM_VISION:-1}"
export LLM_VISION_MODEL="${LLM_VISION_MODEL:-@cf/meta/llama-3.2-11b-vision-instruct}"
exec go run ./cmd/remo
