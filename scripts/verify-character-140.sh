#!/usr/bin/env bash
# Run inside the isolated suite lock. Only the explicit career mode runs 3x to 140.
set -euo pipefail
mode=${1:-quick}
case "$mode" in
  quick|origins|route|career) ;;
  *) echo "usage: bash scripts/verify-character-140.sh [quick|origins|route|career]" >&2; exit 2 ;;
esac

# Go runs each test from its own package directory.
inputs=(STONEAGE_TEST_DATA STONEAGE_FISHING_AREA_TEST_DATA)
if [[ "$mode" == quick ]]; then
  inputs+=(STONEAGE_TEST_CLIENT)
  command -v node >/dev/null || { echo "Node.js required for delivered client tests" >&2; exit 2; }
fi
for var in "${inputs[@]}"; do
  [[ -d "${!var:-}" ]] || { echo "Missing directory for $var" >&2; exit 2; }
  dir=$(cd -- "${!var}" && pwd -P)
  export "$var=$dir"
done
cd -- "$(dirname -- "$0")/../server"

# A successful go test exit can also mean every named test was skipped or renamed.
check_suite() {
  local package=$1
  shift
  local IFS='|'
  go test -p 1 -parallel 1 -count=1 -timeout 240m -v -run "^($*)$" "$package" |
    awk -v names="$*" -v mode="$mode" '
      BEGIN { n=split(names, expected, /[|]/) }
      { print }
      $1=="---" && $2=="PASS:" { passed[$3]=1 }
      $1=="---" && $2=="SKIP:" { failed=1 }
      /^START rate=3 lv=1 gold=100 / { fresh=1 }
      /^STEP / && / lv=140 / && / state=done / { finished=1 }
      END {
        for (i=1; i<=n; i++)
          if (!passed[expected[i]]) {
            print "Missing pass for " expected[i] > "/dev/stderr"
            failed=1
          }
        if (mode=="origins" && !(passed["TestTrainingOrigins/0"] &&
            passed["TestTrainingOrigins/2"] && passed["TestTrainingOrigins/3"])) {
          print "Missing an origin replay" > "/dev/stderr"
          failed=1
        }
        if (mode=="career" && !(fresh && finished)) {
          print "Missing normal-rate start or level 140 completion" > "/dev/stderr"
          failed=1
        }
        exit failed
      }'
}

export STONEAGE_TRAINING_CAREER=1
case "$mode" in
  quick)
    check_suite ./internal/world TestTrainingCatalog TestCharacterTrainingAdultGate TestTrainingPairRequirementsInGuide \
      TestTrainingStageAndClinicalConsent \
      TestTrainingLoyaltyGate TestTrainingClinicRoundTrip TestTrainingAvoidsBlockedArea \
      TestTrainingWaitsForFreshFloorDown TestTrainingCampaignAdvancesFromFishingRecordPoint \
      TestResidentChoosesTrainingAndContinuesAfterSettlement
    check_suite ./cmd/saserver TestClientAssistControllerAndBattlePolicy TestClientPublicGuide ;;
  origins) check_suite ./internal/world TestTrainingOrigins ;;
  route) check_suite ./internal/world TestAcceleratedTrainingRoute ;;
  career) check_suite ./internal/world TestPureTrainingCareer ;;
esac
