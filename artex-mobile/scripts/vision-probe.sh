#!/usr/bin/env bash
B="iVBORw0KGgoAAAANSUhEUgAAAGAAAABgCAIAAABt+uBvAAABTklEQVR42u3bW3KDMBAEwLCl+1+ZHCDWF0I7cnp/bcPQTPEow3Xf94+ZTyEABAgQIECAAAEyn2a8u/jrmn50yBX82Ioy+1ow1migmf0wkmk008QzjQiaYKbK0tmw5H1Ab29DhlFFpw8wqvTc3UZ1QOJWozoja59RHdP2prW7WV0FlHDS7cigQUuAYq5r9yfRoOdAOfXpyKNBgAC1AqUdgLan0iBAgAABAgQIEKDPk/lYwcZUGgQIUDdQ2mFobx4NWgKUU6LtSTRoFVBCiToyaNBCoN4SNa29jkjZuG/qgKytza30xN0nh4rOHXDqHI/Sv/r/1Fxn52ordA/HXLuPNVuycJ9+27saC5m++W2fh0z/5X2xv1vrjcNzq+FmFRAgQIAAAQJkAAECBAgQIECADCBAgAABAgQIkAEECBAgQCfMODH0zmdGNAgQIECd8wsFEU/TEMvm3gAAAABJRU5ErkJggg=="
M="@cf/meta/llama-3.2-11b-vision-instruct"
U="$LLM_BASE_URL"; N="${U%/v1}/run/$M"
H=(-H "Authorization: Bearer $LLM_API_KEY" -H "Content-Type: application/json")
run(){ echo "== $1"; curl -s -m 90 -w " [%{http_code}]" "$2" "${H[@]}" -d @/tmp/req.json | tail -c 350; echo; }
jq -n --arg b "$B" --arg m "$M" '{model:$m,max_tokens:80,messages:[{role:"system",content:"Describe images."},{role:"user",content:[{type:"text",text:"what colors and shapes"},{type:"image_url",image_url:{url:("data:image/png;base64,"+$b)}}]}]}' > /tmp/req.json; run v1-system-compat "$U/chat/completions"
jq -n --arg b "$B" '{max_tokens:80,messages:[{role:"user",content:"what colors and shapes"}],image:("data:image/png;base64,"+$b)}' > /tmp/req.json; run v2-native-dataurl "$N"
jq -n --arg b "$B" '{max_tokens:80,prompt:"what colors and shapes",image:$b}' > /tmp/req.json; run v3-native-b64 "$N"
jq -n --arg b "$B" --arg m "$M" '{model:$m,max_tokens:80,messages:[{role:"user",content:[{type:"text",text:"what colors and shapes"},{type:"image_url",image_url:{url:("data:image/png;base64,"+$b)}}]}]}' > /tmp/req.json; run v4-compat-nosys-nonstream "$U/chat/completions"
