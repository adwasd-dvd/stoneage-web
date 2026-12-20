#!/usr/bin/env bash
# Run under the shared suite lock, only with synthetic inputs.
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/.." && pwd -P)
mode=${1:-quick}
for key in STONEAGE_TEST_DATA STONEAGE_FISHING_AREA_TEST_DATA STONEAGE_SCRIPT_TEST_DATA; do
  test -e "${!key:?missing test data or script library}"
  export "$key=$(realpath "${!key}")"
done
cd "$root/server"
case "$mode" in
  quick)
    command -v node >/dev/null
    STONEAGE_TEST_CLIENT=$(realpath "${STONEAGE_TEST_CLIENT:?v0.2.3 client required}")
    export STONEAGE_TEST_CLIENT
    tests='TestMarefiaHuntRoad|TestMarefiaHuntResident|TestMarefiaStoneSources|TestMarefiaSocketSeries|TestMilestoneStoneStop|TestMarefiaFullStones|TestClientAssistControllerAndBattlePolicy|TestClientPublicGuide'
    go test -p 1 -parallel 1 -count=1 -v -run "^($tests)$" ./internal/world ./cmd/saserver |
      awk -v names="$tests" '
        BEGIN {n=split(names, expected, /[|]/)}
        {print}
        /--- SKIP:/ {bad=1}
        /^--- PASS:/ {passed[$3]++}
        END {for(i=1;i<=n;i++) if(passed[expected[i]]!=1) bad=1;exit bad}'
    ;;
  career)
    # The checkpoint must be the original level-one claim. Validate the
    # entire manifest, including the source observation clock, before/after.
    dir=$(realpath "${STONEAGE_MM_ARCHIVE:?sealed synthetic run required}")
    case ${2:-} in baseline|checkpoint) cohort=$2 ;; *) exit 2 ;; esac
    [[ ${3:-} =~ ^[1-8]$ ]] || exit 2
    verify() { (cd "$dir" && sha256sum -c --quiet SHA256SUMS); }
    verify
    trap 'verify || exit 1' EXIT
    file="saves/$cohort-4/mm.json"
    grep -Eq "^[0-9a-f]{64}  (\./)?${file%.json}\.json$" "$dir/SHA256SUMS"
    export STONEAGE_MM_CHECKPOINT="$dir/$file" STONEAGE_MM_REPLICA=$3
    export STONEAGE_MM_WINDOW=${STONEAGE_MM_WINDOW:-90000}
    export STONEAGE_MM_ELAPSED=${STONEAGE_MM_ELAPSED:?seconds at verified claim required}
    mkdir -p "$HOME/stoneage-archive"
    out=$(mktemp -d "$HOME/stoneage-archive/issue-2570-mm-$cohort-$3-XXXXXXXX")
    export STONEAGE_MILESTONE_OUTPUT="$out"
    rc=0
    go test -p 1 -parallel 1 -count=1 -timeout=90m -v -run '^TestMMTraining$' ./internal/world >"$out/test.log" 2>&1 || rc=$?
    (cd "$out" && find . -type f \( -name "*.json" -o -name "test.log" \) -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS && sha256sum --quiet -c SHA256SUMS)
    grep -E '^MARK mm-5 |^--- (PASS|FAIL|SKIP)' "$out/test.log" || true
    (( rc == 0 )) && grep -q '^--- PASS: TestMMTraining ' "$out/test.log" &&
      grep -q '^MARK mm-5 mm79 .*lv=140 trans=0$' "$out/test.log" || exit 1
    ;;
  *) echo "Usage: bash scripts/verify-mm.sh quick | career {baseline|checkpoint} SEED" >&2; exit 2 ;;
esac
