#!/usr/bin/env bash
# Run under the usual suite lock. Each long run gets its own synthetic saves.
set -euo pipefail
umask 077
mode=${1:-quick}
case "$mode" in
  quick|check) [[ $# -le 1 ]] || exit 2; mode=quick ;;
  dual|trio) [[ $# == 2 && $2 =~ ^[012]$ ]] || { echo "Specify one build: 0, 1 or 2" >&2; exit 2; } ;;
  *) echo "Usage: bash scripts/verify-pets-140.sh quick | {dual|trio} {0|1|2}" >&2; exit 2 ;;
esac
STONEAGE_TEST_DATA="$(cd "${STONEAGE_TEST_DATA:?set the base data directory}" && pwd -P)"
STONEAGE_FISHING_AREA_TEST_DATA="$(cd "${STONEAGE_FISHING_AREA_TEST_DATA:?set the fishing data directory}" && pwd -P)"
export STONEAGE_TEST_DATA STONEAGE_FISHING_AREA_TEST_DATA
root=$(cd "$(dirname "$0")/.." && pwd -P)
if [[ $mode == quick ]]; then
  command -v node >/dev/null
  client=$(cd "${STONEAGE_TEST_CLIENT:?set the v0.2.3 client directory}" && pwd -P)
  export STONEAGE_TEST_CLIENT=$client
  cd "$root/server"
  tests='TestTrainingPetCatalog|TestTrainingPlayerPair|TestTrainingPairDecision|TestTrioCatalog|TestTrioPlayer|TestTrioRestart|TestClientAssistControllerAndBattlePolicy|TestClientPublicGuide'
  go test -count=1 -p 1 -parallel 1 -v -run "^($tests)$" ./internal/world ./cmd/saserver |
    awk -v tests="$tests" '
      {print}
      /--- SKIP:/ {bad=1}
      /^--- PASS:/ {passed[$3]++}
      END {
        n=split(tests, wanted, /[|]/)
        for (i=1; i<=n; i++) if (passed[wanted[i]] != 1) {
          print "Missing or duplicated result", wanted[i]
          bad=1
        }
        exit bad+0
      }'
  exit
fi

name=TestDualPetTraining
prefix=dual-pets
if [[ $mode == trio ]]; then
  name=TestTrioCareer
  prefix=trio
fi
cache="$HOME/.cache/stoneage-work"
archive="$HOME/stoneage-archive"
mkdir -p "$cache" "$archive"
for dir in / "$cache" "$archive"; do
  available=$(df -B1 --output=avail "$dir" | tail -1)
  ((available >= 40*1024*1024*1024)) || { echo "Insufficient free space" >&2; exit 1; }
done
work=$(mktemp -d "$cache/issue-2570-pets-build-XXXXXXXX")
trap 'rm -f "$work/world.test"; rmdir "$work"' EXIT
export TMPDIR=$work
cd "$root/server"
go test -p 1 -c -o "$work/world.test" ./internal/world
out=$(mktemp -d "$archive/issue-2570-$mode-$2-XXXXXXXX")
cd "$out"
printf '#2570 synthetic training checkpoint. Recheck retention within 7 days of issue closure.\n' >OWNER
export STONEAGE_TRAINING_CAREER=1 STONEAGE_KEEP_PETS=1
"$work/world.test" -test.parallel=1 -test.count=1 -test.timeout=6h -test.v -test.run "^$name$/^$2$" |
  tee career.log |
  awk -v name="$name/$2" -v trio="$mode" '
    /--- SKIP:/ {bad=1}
    /--- PASS:/ && $3 == name {passed++}
    /^PAIR .*rate=3 .*levels=1\/1 share=true / {started++}
    /^EVENT autonomous start / {autonomous++}
    /^PETS .*lv=140\/140 .*state=done / {finished++}
    /dual pet save and fresh login verified/ {verified++}
    /^PAIR |^EVENT autonomous start |^PETS .*state=done |--- (PASS|SKIP|FAIL):/ {print}
    END {exit (bad || started != 1 || (trio == "trio" && autonomous != 1) || finished != 1 || verified != 1 || passed != 1)}'
test -s "$prefix-$2.json"
sha256sum "$prefix-$2.json" > SHA256SUMS
sha256sum --quiet -c SHA256SUMS
printf 'Verified %s. Local checkpoint directory %s\n' "$name/$2" "${out##*/}"
