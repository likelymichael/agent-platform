#!/usr/bin/env bash
# End-to-end checks against the running gateway. These call real models and cost
# a fraction of a cent. Keys and containers created here are removed on exit.
set -euo pipefail
cd "$(dirname "$0")/.."

[ -f .env ] || { echo "No .env file: run 'cp .env.example .env' and fill it in." >&2; exit 1; }
set -a
# shellcheck disable=SC1091
. ./.env
set +a

export GATEWAY_URL="http://127.0.0.1:${GATEWAY_PORT:-4000}"
PIPELINE_DIR="${JOB_PIPELINE_DIR:-../job-pipeline}"
RUN="smoke-$$"
OUTAGE="agent-platform-$RUN-outage"
TMP="$(mktemp -d)"
failed=0

cleanup() {
  docker rm -f "$OUTAGE" >/dev/null 2>&1 || true
  # The header goes through a private file so the key never shows up in `ps`.
  (umask 077; printf 'Authorization: Bearer %s\n' "$LITELLM_MASTER_KEY" >"$TMP/admin")
  for name in main tiny; do
    if [ -s "$TMP/$name" ]; then
      curl -sf -m 15 -o /dev/null -H "@$TMP/admin" -H 'content-type: application/json' \
        -d "{\"key_aliases\":[\"$RUN-$name\"]}" "$GATEWAY_URL/key/delete" ||
        echo "warning: could not delete key $RUN-$name" >&2
    fi
  done
  rm -rf "$TMP"
}
trap cleanup EXIT

pass() { echo "PASS  $1"; echo "      ${2:0:450}"; }
fail() { echo "FAIL  $1"; echo "      ${2:0:450}"; failed=1; }

# new_key NAME MODELS BUDGET
new_key() {
  ./bin/agentctl key create --name "$RUN-$1" --models "$2" --budget "$3" --period 1d --out "$TMP/$1" >/dev/null
}

# ask URL KEY MODEL MAX_TOKENS sets STATUS, SERVED_BY, COST and BODY.
ask() {
  (umask 077; printf 'x-api-key: %s\n' "$(cat "$TMP/$2")" >"$TMP/auth")
  STATUS="$(curl -s -m 150 -o "$TMP/body" -D "$TMP/headers" -w '%{http_code}' \
    -H "@$TMP/auth" -H 'content-type: application/json' -H 'anthropic-version: 2023-06-01' \
    -d "{\"model\":\"$3\",\"max_tokens\":$4,\"messages\":[{\"role\":\"user\",\"content\":\"Reply with one word: pong\"}]}" \
    "$1/v1/messages")" || true
  SERVED_BY="$(header x-litellm-model-name)"
  COST="$(header x-litellm-response-cost)"
  BODY="$(cat "$TMP/body" 2>/dev/null || true)"
}

header() { tr -d '\r' <"$TMP/headers" | awk -F': ' -v h="$1" 'tolower($1) == h { print $2 }'; }

curl -sf -m 10 -o /dev/null "$GATEWAY_URL/health/readiness" ||
  { echo "No healthy gateway at $GATEWAY_URL: run 'make up' first." >&2; exit 1; }

# The same gateway and database, but Claude's address refuses connections.
# Started now so it can boot while the other checks run.
docker compose run -d --no-deps --name "$OUTAGE" -p 127.0.0.1::4000 \
  -e ANTHROPIC_API_BASE=http://127.0.0.1:9 litellm >/dev/null 2>&1 ||
  { echo "Could not start the outage gateway." >&2; exit 1; }

new_key main scoring 0.05
new_key tiny scoring 0.00001

T="a normal request succeeds and its cost is recorded"
ask "$GATEWAY_URL" main scoring 50
if [ "$STATUS" != 200 ]; then
  fail "$T" "HTTP $STATUS: $BODY"
else
  spend=""
  for _ in $(seq 1 20); do # spend is written to Postgres about every 10s
    spend="$(./bin/agentctl spend --key-name "$RUN-main" | awk '/^All time:/ { print $3 }')"
    [ "$spend" != '$0.000000' ] && break
    sleep 2
  done
  if [ -n "$spend" ] && [ "$spend" != '$0.000000' ]; then
    pass "$T" "served by $SERVED_BY, response cost \$$COST, recorded spend $spend"
  else
    fail "$T" "HTTP 200, but no spend was recorded within 40s"
  fi
fi

T="a key over its budget is rejected"
sent=0
for _ in $(seq 1 6); do
  ask "$GATEWAY_URL" tiny scoring 10
  [ "$STATUS" = 200 ] || break
  sent=$((sent + 1))
done
if [ "$sent" -ge 1 ] && [ "$STATUS" = 422 ] && [[ "$BODY" == *budget_exceeded* ]]; then
  pass "$T" "$sent request(s) allowed, then HTTP 422: $BODY"
else
  fail "$T" "$sent request(s) allowed, then HTTP $STATUS: $BODY"
fi

T="a key asking for a model it isn't allowed to use is rejected"
ask "$GATEWAY_URL" main drafting 10
if [ "$STATUS" = 403 ] && [[ "$BODY" == *key_model_access_denied* ]]; then
  pass "$T" "HTTP 403: $BODY"
else
  fail "$T" "HTTP $STATUS: $BODY"
fi

T="with Claude unreachable, the request succeeds through OpenAI"
url="http://$(docker port "$OUTAGE" 4000/tcp | head -1)"
for _ in $(seq 1 60); do
  curl -sf -m 5 -o /dev/null "$url/health/readiness" && break
  sleep 2
done
ask "$url" main scoring 2000
if [ "$STATUS" = 200 ] && [[ "$SERVED_BY" == openai/* ]]; then
  pass "$T" "served by $SERVED_BY, response cost \$$COST"
else
  fail "$T" "HTTP $STATUS, served by ${SERVED_BY:-nobody}: $BODY"
fi

T="the job pipeline scores jobs through the gateway"
if [ ! -x "$PIPELINE_DIR/.venv/bin/python" ] || [ ! -f "$PIPELINE_DIR/pipeline.py" ]; then
  echo "SKIP  $T"
  echo "      not found or not installed at $PIPELINE_DIR; set JOB_PIPELINE_DIR"
elif ANTHROPIC_BASE_URL="$GATEWAY_URL" ANTHROPIC_API_KEY="$(cat "$TMP/main")" \
  SCORING_MODEL=scoring DRAFTING_MODEL=drafting LLM_MAX_RETRIES=0 \
  "$PIPELINE_DIR/.venv/bin/python" "$PIPELINE_DIR/pipeline.py" >"$TMP/out" 2>"$TMP/err" &&
  grep -q '^\[scoring served by ' "$TMP/err"; then
  # Only a count is shown: a real pipeline's output could be private.
  pass "$T" "$(grep -c . "$TMP/out") job(s) scored; $(sort -u "$TMP/err" | head -1)"
else
  fail "$T" "$(tail -1 "$TMP/err")"
fi

echo
[ "$failed" = 0 ] && echo "Smoke tests passed." || echo "Smoke tests FAILED."
exit "$failed"
