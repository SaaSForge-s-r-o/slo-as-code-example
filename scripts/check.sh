#!/usr/bin/env bash
# Every offline check of this repository: no credentials, no Grafana, no running containers.
# CI runs exactly this. Needs go, promtool, terraform (>= 1.7) and docker (for the Alloy and
# Compose checks; set SKIP_DOCKER=1 to leave those out).
set -euo pipefail
cd "$(dirname "$0")/.."

step() { printf '\n== %s\n' "$*"; }

step "service: format, vet, unit tests"
( cd app
  unformatted=$(gofmt -l .)
  [ -z "$unformatted" ] || { echo "gofmt needed: $unformatted" >&2; exit 1; }
  go vet ./...
  go test ./... )

step "Prometheus: rule syntax, then the simulated scenarios"
promtool check rules prometheus/rules/*.yaml
promtool test rules prometheus/tests/*.test.yaml

step "the keep-list is the same in Prometheus and in Alloy"
keep_prom=$(grep -o 'regex: traefik_[^ ]*' prometheus/prometheus.yml | sed 's/^regex: //')
keep_alloy=$(grep -o 'regex *= *"traefik_[^"]*"' alloy/config.alloy | sed -E 's/^regex *= *"//; s/"$//')
[ -n "$keep_prom" ] && [ "$keep_prom" = "$keep_alloy" ] || { echo "keep-lists differ:"; echo " prometheus: $keep_prom"; echo " alloy:      $keep_alloy"; exit 1; } >&2
echo "same: $keep_prom"

step "Terraform: format, validate, test against a mock provider"
( cd terraform
  terraform fmt -check -recursive
  terraform init -backend=false -input=false >/dev/null
  terraform validate
  terraform test )

if [ "${SKIP_DOCKER:-0}" != 1 ]; then
  step "Compose and Alloy configuration"
  docker compose config -q
  docker run --rm -v "$PWD/alloy/config.alloy:/config.alloy:ro" grafana/alloy:v1.22.1 fmt /config.alloy >/dev/null
  echo "ok"
fi

printf '\nAll checks passed.\n'
