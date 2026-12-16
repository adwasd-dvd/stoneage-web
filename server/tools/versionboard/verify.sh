#!/usr/bin/env bash
set -euo pipefail
root=$(realpath "$1")
q=$(realpath "$2")
out=$(realpath "$3")
cd "$q/source/server"
export STONEAGE_TEST_DATA="$q/pkg/gamedata" STONEAGE_TEST_CLIENT="$q/pkg/client"
export STONEAGE_SCRIPT_TEST_DATA="$q/pkg/scripts.json" STONEAGE_SHARED_TEST_LIBRARY="$q/pkg/scripts.json"
export STONEAGE_FISHING_AREA_TEST_DATA="$root/docs/ok-gmsv-data"
GOMAXPROCS=2 go test -p 1 -count=1 -v -run 'Abu|HospitalLanding|^TestClient|^TestPatchBattleDone' ./internal/world ./cmd/saserver >"$out/p1.log" 2>&1
if grep -E -- '--- (SKIP|FAIL)' "$out/p1.log"; then exit 1; fi
grep '^--- PASS' "$out/p1.log" |wc -l
