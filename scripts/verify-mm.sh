#!/usr/bin/env bash
# Run under the shared suite lock, only with synthetic inputs.
set -euo pipefail
umask 077
# Legacy synthetic recovery is never a campaign acceptance mode.
unset STONEAGE_MM_RECOVER_BLOCKED
root=$(cd "$(dirname "$0")/.." && pwd -P)
mode=${1:-quick}
for key in STONEAGE_TEST_DATA STONEAGE_FISHING_AREA_TEST_DATA STONEAGE_SCRIPT_TEST_DATA; do
  test -e "${!key:?missing test data or script library}"
  export "$key=$(realpath "${!key}")"
done
cd "$root/server"
# Advance the replay clock by the actual elapsed time of the source run.
# Reject a second matching marker, an unsealed log and manual clock skew.
resume_clock() {
  local dir=$1 who=$2 mark=$3 start=$4 values
  grep -Eq '^[0-9a-f]{64}  (\./)?test[.]log$' "$dir/SHA256SUMS"
  local origin
  origin=$(awk -v who="$who" '$1=="ORIGIN" && $2==who && $3~/^elapsed=[0-9]+$/ { print substr($3,9) }' "$dir/test.log")
  [[ $origin == "$start" ]] || return 1
  values=$(awk -v who="$who" -v mark="$mark" '
    $1=="MARK" && $2==who && $3==mark && $4~/^s=[0-9]+$/ { print substr($4,3) }
  ' "$dir/test.log")
  [[ $values =~ ^[0-9]+$ ]] || return 1
  local elapsed=$((start + 10#$values))
  [[ -z ${STONEAGE_MM_ELAPSED:-} || $STONEAGE_MM_ELAPSED == "$elapsed" ]] || return 1
  export STONEAGE_MM_ELAPSED=$elapsed
}

# Never inherit live inventory permissions into isolated tests. Each run
# has a separate opt-in for each class of irreversible item consumption.
check_consent() {
  local n=false s=false r=false batch=false
  if [[ $mode != bless && ${STONEAGE_AI_MM_REJECTED_NECKLACE_CLEANUP:-0} == 1 ]]; then n=true; fi
  if [[ ${STONEAGE_AI_MM_SURPLUS_CLEANUP:-0} == 1 ]]; then s=true; fi
  if [[ ${STONEAGE_AI_MM_BLESSING_RESIDUE:-0} == 1 ]]; then r=true; fi
  if [[ $r == true && ${STONEAGE_MM_TEST_RESIDUE:-0} == batch ]]; then batch=true; fi
  [[ $(grep -c '^CONSENT ' "$out/test.log") == 1 ]]
  grep -Fx "CONSENT necklaces=$n surplus=$s residue=$r batch=$batch recover=false" "$out/test.log"
}

case $mode in
  natural|claim|bless|level|career)
    unset STONEAGE_AI_MM_BLESSING_RESIDUE STONEAGE_AI_MM_SURPLUS_CLEANUP STONEAGE_AI_MM_REJECTED_NECKLACE_CLEANUP
    export STONEAGE_AI_MM_SURPLUS_CLEANUP=${STONEAGE_MM_TEST_SURPLUS:-0}
    if [[ $mode != bless ]]; then
      export STONEAGE_AI_MM_REJECTED_NECKLACE_CLEANUP=${STONEAGE_MM_TEST_NECKLACES:-0}
    fi
    if [[ $mode == bless || $mode == natural ]]; then
      case ${STONEAGE_MM_TEST_RESIDUE:-0} in 1|batch) export STONEAGE_AI_MM_BLESSING_RESIDUE=1 ;; esac
    fi
    ;;
esac
case "$mode" in
  quick)
    command -v node >/dev/null
    STONEAGE_TEST_CLIENT=$(realpath "${STONEAGE_TEST_CLIENT:?v0.2.3 client required}")
    export STONEAGE_TEST_CLIENT
    tests='TestMMFourthDose|TestMMFinalFieldReserve|TestMMTravelBottles|TestMMBowPressure|TestMMGuardFocus|TestMMGuardSpike|TestMMFinalRation|TestMMBlueReturn|TestMMStoreIntermediate|TestMMHuntRationRoom|TestMMLandingRoom|TestMMReturnSocketFirst|TestMMDoorRation|TestMarefiaKelStock|TestMMDeepPracticeClinic|TestMMFinalStockExchange|TestMMKelExistingTicket|TestMMFinalPracticeAid|TestMMStoreOre|TestMMStorePastHuntTickets|TestMMHuntReserve|TestMMTransitGuards|TestMMFireHold|TestMMFirePair|TestMMFireRefill|TestRebirthMilestoneWestGate|TestMMBlessingRecovery|TestMMKelAfterScenery|TestMMVillageSmallRation|TestMMTravelRoom|TestMMEscortCare|TestMMProgressFare|TestResidentMarefiaBlueRecovery|TestMarefiaStoneCleanupConsent|TestPlayerMMDeclineTakeover|TestRebirthTravelWesternGate|TestMilestoneGuide|TestResidentMarefiaArrival|TestResidentMarefiaArrivalGuards|TestResidentMarefiaOfferRechecksAtDispatch|TestYoungMMResumeNursery|TestYoungMMResumeKatan|TestResidentMMShinzoClinic|TestResidentMMShinzoRetry|TestResidentMMShinzoJadeRetry|TestResidentMMShinzoPair|TestResidentMMShinzoDefeat|TestMarefiaStoneCampaignEscape|TestMarefiaStoneHuntHold|TestMarefiaStoneCampaignGuards|TestMarefiaStoneProgress|TestMarefiaStoneGates|TestMarefiaStoneDrops|TestPlayerMMSceneryOnly|TestPlayerMMFeedOnly|TestPlayerMMStandaloneGuide|TestPlayerMMBlessingNeedsNativeConfirmation|TestPlayerMMCapSequence|TestPlayerMMClaimAndSightseeing|TestPlayerMMEarlyPractice|TestPlayerMMGoalJourneys|TestPlayerMMHuntSelection|TestPlayerMMNursery|TestPlayerMMSpend|TestMarefiaStoneYield|TestMarefiaHuntRoad|TestMarefiaHuntResident|TestMarefiaStoneSources|TestMarefiaSocketSeries|TestMilestoneStoneStop|TestRebirthMilestoneMMRouteChoice|TestRebirthMilestoneOrderGuide|TestMilestoneMarefiaTrade|TestOriginalMMTarget|TestMMCampaignBlessingTarget|TestResidentPetBlessing|TestMarefiaFullStones|TestClientAssistControllerAndBattlePolicy|TestClientPublicGuide'
    go test -p 1 -parallel 1 -count=1 -v -run "^($tests)$" ./internal/world ./cmd/saserver |
      awk -v names="$tests" '
        BEGIN {n=split(names, expected, /[|]/)}
        {print}
        /--- SKIP:/ {bad=1}
        /^--- PASS:/ {passed[$3]++}
        END {for(i=1;i<=n;i++) if(passed[expected[i]]!=1) bad=1;exit bad}'
    ;;
  stones)
    [[ ${STONEAGE_AI_MM_REJECTED_NECKLACE_CLEANUP:-} == 1 ]] || { echo 'Set STONEAGE_AI_MM_REJECTED_NECKLACE_CLEANUP=1 for the synthetic stone run' >&2; exit 2; }
    export STONEAGE_MM_STONE_FULL=1
    go test -p 1 -parallel 1 -count=1 -timeout=90m -v -run '^TestMarefiaStoneCircuit$' ./internal/world |
      awk '{print} /^--- PASS: TestMarefiaStoneCircuit /{ok++} /--- SKIP:/{bad=1} END{exit bad || ok!=1}'
    ;;
  bless)
    case ${2:-} in baseline|checkpoint) cohort=$2 ;; *) exit 2 ;; esac
    [[ ${3:-} =~ ^[1-8]$ ]] || exit 2
    dir=$(realpath "${STONEAGE_MM_ARCHIVE:?sealed career result required}")
    controls=$(realpath "${STONEAGE_MILESTONE_CONTROLS:?original synthetic controls required}")
    verify() { (cd "$dir" && sha256sum -c --quiet SHA256SUMS) && (cd "$controls" && sha256sum -c --quiet SHA256SUMS); }
    verify
    trap 'verify || exit 1' EXIT
    grep -Eq "^[0-9a-f]{64}  (\./)?$cohort[.]json$" "$controls/SHA256SUMS"
    mapfile -t checkpoints < <(sed -nE 's@^[0-9a-f]{64}  (\./)?(issue-2570-mm-[0-9]+/mm79[.]json)$@\2@p' "$dir/SHA256SUMS")
    [[ ${#checkpoints[@]} == 1 ]]
    export STONEAGE_MM_SOURCE=$cohort STONEAGE_MM_REPLICA=$3 STONEAGE_MILESTONE_CONTROLS=$controls
    export STONEAGE_MM_CHECKPOINT="$dir/${checkpoints[0]}" STONEAGE_MM_WINDOW=${STONEAGE_MM_WINDOW:-30000}
    grep -Eq '^[0-9a-f]{64}  (\./)?clock[.]log$' "$dir/SHA256SUMS"
    read -r label kind start <"$dir/clock.log"
    [[ $label == SOURCE && $kind == "$cohort" && $start =~ ^[1-9][0-9]*$ ]]
    resume_clock "$dir" mm-5 mm79 "$start"
    mkdir -p "$HOME/stoneage-archive"
    out=$(mktemp -d "$HOME/stoneage-archive/issue-2570-bless-$cohort-$3-XXXXXXXX")
    export STONEAGE_MILESTONE_OUTPUT=$out
    rc=0
    go test -p 1 -parallel 1 -count=1 -timeout=90m -v -run '^TestMMBlessingReplay$' ./internal/world >"$out/test.log" 2>&1 || rc=$?
    check_consent
    (cd "$out" && find . -type f \( -name "*.json" -o -name "*.log" \) -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS && sha256sum --quiet -c SHA256SUMS)
    grep -E '^MARK |^--- (PASS|FAIL|SKIP)' "$out/test.log" || true
    (( rc==0 )) && grep -q '^--- PASS: TestMMBlessingReplay ' "$out/test.log" &&
      grep -q '^MARK mm-6 pet-trans .*lv=140 trans=0 petLv=1 petTrans=1$' "$out/test.log" || exit 1
    ;;
  claim|natural)
    case ${2:-} in baseline|checkpoint) cohort=$2 ;; *) exit 2 ;; esac
    [[ ${3:-} =~ ^[1-8]$ ]] || exit 2
    dir=$(realpath "${STONEAGE_MILESTONE_CONTROLS:?sealed synthetic controls required}")
    verify() { (cd "$dir" && sha256sum -c --quiet SHA256SUMS); }
    verify
    trap 'verify || exit 1' EXIT
    for tag in baseline checkpoint; do
      grep -Eq "^[0-9a-f]{64}  (\./)?$tag[.]json$" "$dir/SHA256SUMS"
    done
    mkdir -p "$HOME/stoneage-archive"
    out=$(mktemp -d "$HOME/stoneage-archive/issue-2570-mm-$mode-$cohort-$3-XXXXXXXX")
    export STONEAGE_MILESTONE_OUTPUT="$out/saves" STONEAGE_MILESTONE_CONTROLS="$dir"
    mkdir "$out/saves"
    export STONEAGE_MM_REPLICA=$3 STONEAGE_MM_GROUP=$mode
    rc=0
    go test -p 1 -parallel 1 -count=1 -timeout=90m -v -run "^TestMMCampaign$/^$cohort$/^4$" ./internal/world >"$out/test.log" 2>&1 || rc=$?
    check_consent
    (cd "$out" && find . -type f \( -name "*.json" -o -name test.log \) -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS && sha256sum --quiet -c SHA256SUMS)
    grep -E '^MARK |^COST |^--- (PASS|FAIL|SKIP)' "$out/test.log" || true
    (( rc == 0 )) && grep -q '^--- PASS: TestMMCampaign ' "$out/test.log" || exit 1
    grep -q "^MARK $cohort-4 mm .*lv=140 trans=0$" "$out/test.log"
    if [[ $mode == natural ]];then
      for mark in mm79 before-pet pet-trans; do
        grep -q "^MARK $cohort-4 $mark .*lv=140 trans=0$" "$out/test.log"
      done
    fi
    ;;
  career|level)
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
    export STONEAGE_MM_GROUP=full
    if [[ $mode == level ]];then export STONEAGE_MM_GROUP=A;fi
    export STONEAGE_MM_CHECKPOINT="$dir/$file" STONEAGE_MM_REPLICA=$3
    export STONEAGE_MM_WINDOW=${STONEAGE_MM_WINDOW:-400000}
    case $cohort in
      baseline) start=9518535; digest=acad97d4fd57dd17026c6b159bfc749c7e0eb5ad950a18e08e369bf3c9d66394 ;;
      checkpoint) start=10112970; digest=534267ae0475a007a6fdbd8dfdc3b50a6de9f269503daa8d69c1dca3380b7ea8 ;;
    esac
    grep -Eq "^$digest  (\./)?saves/$cohort-4/origin[.]json$" "$dir/SHA256SUMS"
    resume_clock "$dir" "$cohort-4" mm "$start"
    mkdir -p "$HOME/stoneage-archive"
    out=$(mktemp -d "$HOME/stoneage-archive/issue-2570-mm-$cohort-$3-XXXXXXXX")
    export STONEAGE_MILESTONE_OUTPUT="$out"
    printf 'SOURCE %s %s\n' "$cohort" "$STONEAGE_MM_ELAPSED" >"$out/clock.log"
    rc=0
    go test -p 1 -parallel 1 -count=1 -timeout=90m -v -run '^TestMMTraining$' ./internal/world >"$out/test.log" 2>&1 || rc=$?
    check_consent
    (cd "$out" && find . -type f \( -name "*.json" -o -name "*.log" \) -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS && sha256sum --quiet -c SHA256SUMS)
    grep -E '^MARK mm-5 |^--- (PASS|FAIL|SKIP)' "$out/test.log" || true
    tag=mm79
    if [[ $mode == level ]];then tag=level-only-79;fi
    (( rc == 0 )) && grep -q '^--- PASS: TestMMTraining ' "$out/test.log" &&
      grep -q "^MARK mm-5 $tag .*lv=140 trans=0$" "$out/test.log" || exit 1
    ;;
  *) echo "Usage: bash scripts/verify-mm.sh quick | stones | {claim|level|career|natural|bless} {baseline|checkpoint} SEED" >&2; exit 2 ;;
esac
