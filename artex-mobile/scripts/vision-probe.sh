#!/usr/bin/env bash
# يجرب نموذج الرؤية مباشرة (stream وغير stream) بصورة صغيرة. المفاتيح من env.
B="iVBORw0KGgoAAAANSUhEUgAAAGAAAABgCAIAAABt+uBvAAABTklEQVR42u3bW3KDMBAEwLCl+1+ZHCDWF0I7cnp/bcPQTPEow3Xf94+ZTyEABAgQIECAAAEyn2a8u/jrmn50yBX82Ioy+1ow1migmf0wkmk008QzjQiaYKbK0tmw5H1Ab29DhlFFpw8wqvTc3UZ1QOJWozoja59RHdP2prW7WV0FlHDS7cigQUuAYq5r9yfRoOdAOfXpyKNBgAC1AqUdgLan0iBAgAABAgQIEKDPk/lYwcZUGgQIUDdQ2mFobx4NWgKUU6LtSTRoFVBCiToyaNBCoN4SNa29jkjZuG/qgKytza30xN0nh4rOHXDqHI/Sv/r/1Fxn52ordA/HXLuPNVuycJ9+27saC5m++W2fh0z/5X2xv1vrjcNzq+FmFRAgQIAAAQJkAAECBAgQIECADCBAgAABAgQIkAEECBAgQCfMODH0zmdGNAgQIECd8wsFEU/TEMvm3gAAAABJRU5ErkJggg=="
for S in true false; do
  jq -n --arg b "$B" --argjson s $S --arg m "${1:-@cf/meta/llama-3.2-11b-vision-instruct}" '{model:$m,stream:$s,max_tokens:100,messages:[{role:"user",content:[{type:"text",text:"what colors and shapes"},{type:"image_url",image_url:{url:("data:image/png;base64,"+$b)}}]}]}' > /tmp/req.json
  echo "stream=$S"
  curl -s -m 90 -w " [%{http_code}]" "$LLM_BASE_URL/chat/completions" -H "Authorization: Bearer $LLM_API_KEY" -H "Content-Type: application/json" -d @/tmp/req.json | tail -c 500
  echo
done
