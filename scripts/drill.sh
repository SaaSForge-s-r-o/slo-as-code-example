#!/usr/bin/env bash
# A fire drill on the local demo: break the bookings API, wait for the page, repair it,
# wait for the page to end. Prints how long each step took. Touches only the containers of
# `docker compose up`; nothing is sent anywhere.
#
#   scripts/drill.sh                 total outage (every request fails)
#   scripts/drill.sh error_rate=0.2  20% of requests fail (takes longer to page)
#   scripts/drill.sh "delay_rate=1&delay_ms=800"   every request is slow: the latency SLO pages
#
# Needs curl and jq. Expected on a stack that has run for more than six hours: a total outage
# pages after about 6 minutes (4 minutes until 2% of the budget is spent, 2 minutes `for`),
# and the page ends about 5 minutes after the repair.
#
# A younger stack pages sooner and keeps paging longer, because its one-hour and six-hour
# windows hold little healthy traffic: the same errors are a larger share of them. There the
# page ends about 30 minutes after the repair, when the errors have left the 30-minute
# window. The README explains both effects.
set -euo pipefail

fault=${1:-error_rate=1}
admin=${ADMIN_URL:-http://localhost:18081}
prom=${PROMETHEUS_URL:-http://localhost:19090}
timeout=${DRILL_TIMEOUT_SECONDS:-2700}

firing() {
  curl -fsS "$prom/api/v1/alerts" |
    jq -r '[.data.alerts[] | select(.labels.alertname == "SLOBudgetBurningFast" and .state == "firing") | .labels.slo] | sort | join(",")'
}

is_firing() { [ -n "$(firing)" ]; }
is_quiet() { [ -z "$(firing)" ]; }

wait_until() { # wait_until <description> <command...>: polls every 15 s
  local what=$1 start=$SECONDS
  shift
  until "$@"; do
    if (( SECONDS - start > timeout )); then
      echo "gave up after ${timeout}s waiting for: $what" >&2
      return 1
    fi
    sleep 15
  done
  echo "$what after $(( SECONDS - start ))s"
}

repair() { curl -fsS -X PUT "$admin/fault" >/dev/null && echo "fault cleared"; }

curl -fsS "$prom/-/ready" >/dev/null || { echo "Prometheus is not reachable at $prom: run docker compose up -d first" >&2; exit 1; }
if [ -n "$(firing)" ]; then
  echo "a page is already firing ($(firing)); wait for it to end before a drill" >&2
  exit 1
fi

trap repair EXIT
echo "$(date -u +%H:%M:%S) injecting fault: $fault"
curl -fsS -X PUT "$admin/fault?$fault" >/dev/null
wait_until "page fired" is_firing
echo "$(date -u +%H:%M:%S) firing for: $(firing)"

trap - EXIT
repair
wait_until "page ended" is_quiet
echo "$(date -u +%H:%M:%S) drill complete"
