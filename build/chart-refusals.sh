#!/usr/bin/env bash
# The configurations the chart must refuse, and the ones it must take. ci.yml and helm-publish.yml both run this one
# file, so the gate a tag runs is the gate every pull request already passed. They were two copies once, and the
# publish copy went stale when discovery began shipping on (a render with discovery.enabled=true is valid now, with
# the private ranges as its default allowedCIDRs), so the tag's chart job failed on a check CI never made.
#
#   build/chart-refusals.sh [chart dir]
set -euo pipefail

CHART=${1:-charts/hotloop-flow}

# A guard that does not fire is worse than no guard: it reads as validated. Assert each one actually fails.
fails() {
  if helm template t "$CHART" "$@" >/dev/null 2>&1; then
    echo "::error::expected this to be rejected: $*"
    exit 1
  fi
}

# And one that rejects what it should take is a chart nobody can install.
works() {
  if ! helm template t "$CHART" "$@" >/dev/null 2>&1; then
    echo "::error::expected this to render: $*"
    helm template t "$CHART" "$@" 2>&1 | tail -5 || true
    exit 1
  fi
}

fails --set network.mode=nonsense
fails --set network.mode=macvlan --set network.macvlan.master=eth1

# Discovery ships on, so turning it on, alone or with a network of your own, is a plain render.
works --set discovery.enabled=true
works --set discovery.enabled=true --set 'discovery.allowedCIDRs={10.0.0.0/24}'
echo "chart refusals ok"
