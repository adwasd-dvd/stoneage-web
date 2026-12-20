#!/usr/bin/env bash
# Issue #2570. Run inside the shared suite lock on an isolated worker.
set -euo pipefail
umask 077
if [[ $# == 1 && $1 == quick ]]; then
  for key in STONEAGE_TEST_DATA STONEAGE_FISHING_AREA_TEST_DATA STONEAGE_SCRIPT_TEST_DATA; do
    test -e "${!key:?missing test data or script library}"
    export "$key=$(realpath -e -- "${!key}")"
  done
  cd "$(dirname "$0")/../server"
  tests='TestResidentChoosesAndCompletesAdultRiteScriptFromVillage|TestResidentFinishesLearnedAdultRiteAfterWorldReload|TestPlayerAssistRunsNativeAdultRite|TestPlayerCaveCampaignCompletesNativeSubflows|TestDarkKnowledgeRequirements|TestDarkKnowledgeLedger|TestDarkChainHelpAtGuardianStop|TestPlayerAssistRebirthUsesNativeRequirementsAndConfirmation|TestPlayerAssistRebirthGuide|TestResidentChoosesAndExecutesCharacterRebirthScript|TestRebirthMilestoneRouteChoice|TestRebirthMilestoneWestGate|TestRebirthMilestoneReservation'
  go test -p 1 -parallel 1 -count=1 -v -run "^($tests)$" ./internal/world |
    awk -v names="$tests" '
      BEGIN {n=split(names, expected, /[|]/)}
      {print}
      /--- SKIP:/ {bad=1}
      /^--- PASS:/ {passed[$3]++}
      END {for(i=1;i<=n;i++) if(passed[expected[i]]!=1) bad=1;exit bad}'
  exit 0
fi

: "${STONEAGE_MILESTONE_CONTROLS:?set the immutable synthetic control directory}"
controls=$(realpath -e -- "$STONEAGE_MILESTONE_CONTROLS")
export STONEAGE_MILESTONE_CONTROLS="$controls"
verify_controls() { (cd "$controls" && sha256sum -c --quiet SHA256SUMS); }
verify_controls

if [[ $# == 2 && $1 == --check-snapshots ]]; then
  archive=$(realpath -e -- "$2")
  mode=check
elif [[ $# == 0 ]]; then
  : "${STONEAGE_MILESTONE_OUTPUT:?set a private parent directory for new evidence}"
  for var in STONEAGE_TEST_DATA STONEAGE_FISHING_AREA_TEST_DATA STONEAGE_SCRIPT_TEST_DATA; do
    export "$var=$(realpath -e -- "${!var}")"
    [[ -n ${!var} ]] || exit 1
  done
  output=$(realpath -m -- "$STONEAGE_MILESTONE_OUTPUT")
  case "$output/" in "$controls/"*) echo 'Output overlaps controls' >&2; exit 2;; esac
  if repo=$(git -C "$(dirname "$0")" rev-parse --show-toplevel 2>/dev/null); then
    case "$output/" in "$repo/"*) echo 'Keep snapshots outside the worktree' >&2; exit 2;; esac
  fi
  mkdir -p -- "$STONEAGE_MILESTONE_OUTPUT"
  archive=$(mktemp -d "$(realpath -e -- "$STONEAGE_MILESTONE_OUTPUT")/issue-2570-rebirth-XXXXXXXX")
  printf '%s\n' '#2570 first three milestone runs. Retain through issue closure + 7 days.' >"$archive/OWNER"
  export STONEAGE_MILESTONE_OUTPUT="$archive/saves"
  mkdir "$STONEAGE_MILESTONE_OUTPUT" "$archive/tmp"
  export TMPDIR="$archive/tmp"
  cd "$(dirname "$0")/../server"
  echo "Local evidence directory: $archive"
  rc=0
  go test -p 1 -parallel 1 -count=1 -timeout=240m -v \
    -run '^TestMilestoneCareer$/^(baseline|checkpoint)$/^[123]$' ./internal/world \
    >"$archive/test.log" 2>&1 || rc=$?
  verify_controls
  if ((rc)); then
    grep -E '^[[:space:]]*--- FAIL: TestMilestoneCareer' "$archive/test.log" >&2 || true
    exit "$rc"
  fi
  mode=run
else
  echo 'usage: verify-rebirth.sh [quick | --check-snapshots ARCHIVE]' >&2
  exit 2
fi

# Check the six histories independently, including when an older archive
# contains other experiments.
python3 - "$mode" "$controls" "$archive" <<'PY'
import hashlib
import json
import re
import sys
from pathlib import Path

mode, controls, archive = sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3])
caves = {39, 40, 42, 46}
prereqs = caves | {4}

def require(ok, message):
    if not ok:
        raise SystemExit(f"rebirth verification failed: {message}")

def checksum(data):
    return hashlib.sha256(data).hexdigest()

def manifest(path):
    result = {}
    for line in (path / "SHA256SUMS").read_text().splitlines():
        digest, name = line.split(maxsplit=1)
        name = str(Path(name.lstrip("*")))
        require(name not in result, "duplicate manifest entry")
        result[name] = digest
    return result

def events(state):
    return {int(s) for s in state["EndEvents"].split(",") if s.strip()}

def guardian_count(state):
    return sum(1 for p in json.loads(state["Pets"])["pets"]
               if p and p["temp"] == 693 and not p.get("away"))

control_hashes = manifest(controls)
hashes = manifest(archive) if mode == "check" else {}
if mode == "run":
    log = (archive / "test.log").read_text()
    passes = re.findall(r"--- PASS: TestMilestoneCareer/([^/ ]+)/([0-9]+) ", log)
    require(len(passes) == 6 and "--- SKIP:" not in log, "expected six executed cases")

for source in ("baseline", "checkpoint"):
    file = source + ".json"
    control = (controls / file).read_bytes()
    require(control_hashes.get(file) == checksum(control), f"{source} checksum")
    original = json.loads(control)
    require(not events(original) & (prereqs | {48}), f"{source} already completed a milestone")
    team = json.loads(original["Pets"])
    ride, battle = team["ride"], team["battle"]
    require(ride != battle and min(ride, battle) >= 0 and
            all(team["pets"][i]["lv"] == 140 for i in (ride, battle)), f"{source} pets")
    for stage in (1, 2, 3):
        case = f"{source}-{stage}"
        if mode == "run":
            require((source, str(stage)) in passes, f"{case} missing PASS")
        def read(tag, required=()):
            name = f"saves/{case}/{tag}.json"
            raw = (archive / name).read_bytes()
            if mode == "check":
                require(hashes.get(name) == checksum(raw), f"{case}/{tag} checksum")
            else:
                hashes[name] = checksum(raw)
            if tag == "origin":
                require(raw == control, f"{case} control mismatch")
            state = json.loads(raw)
            require(state["ID"] == original["ID"], f"{case}/{tag} identity")
            if tag != "after":
                require((state["Level"], state["Trans"]) == (140, 0) and 48 not in events(state),
                        f"{case}/{tag} premature rebirth")
            require(set(required) <= events(state), f"{case}/{tag} missing completion flags")
            return state

        read("origin")
        read("adult", {4})
        if stage >= 2:
            for number in caves:
                read(f"cave-{number}", {4, number})
            read("four", prereqs)
        if stage == 3:
            require(guardian_count(read("guardian", prereqs)) > 0, f"{case} guardian")
            before = read("before", prereqs)
            after = read("after", {48})
            require(before["Floor"] == 32021 and guardian_count(before) > 0,
                    f"{case} Spirit King admission")
            require((after["Level"], after["Trans"], after["Exp"]) == (1, 1, 0)
                    and not events(after) & prereqs, f"{case} reset")
            require(guardian_count(before) == guardian_count(after) + 1,
                    f"{case} guardian consumption")
        else:
            require(not (archive / "saves" / case / "after.json").exists(), f"{case} overrun")

if mode == "run":
    with (archive / "SHA256SUMS").open("x") as f:
        for name in sorted(hashes):
            print(f"{hashes[name]}  {name}", file=f)
print(f"rebirth {mode}: 6/6 cases, adult + four caves + first rebirth")
PY
