#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/.." && pwd)"
sample_dir="$repo_root/cmd/traderouter-sample"

if grep -R -n -E 'RoadRouteOverrides|RailRouteOverrides|SuppliedRoute|DistanceKm[[:space:]]*:[[:space:]]*[0-9]' "$sample_dir" --include='*.go'; then
  echo "Sample road distances must use the internal estimator or a configured RoadRouteProvider such as OSRM." >&2
  echo "Fixed road- or rail-route overrides are not permitted." >&2
  exit 1
fi
