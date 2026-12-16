#!/usr/bin/env bash
set -euo pipefail
umask 077
tool=$(cd "$(dirname "$0")" && pwd)
root=$(realpath "$1")
release=$(realpath "$2")
mkdir -p "$3"
out=$(realpath "$3")
export BOARD_GAME="$release/pkg/gamedata" BOARD_REF="$root/docs/ok-gmsv-data" BOARD_OUT="$out/runtime.json"
python3 "$tool/seal.py" start collect "$1" "$2" "$out"
cd "$release/source/server"
python3 - "$tool" "$out" <<'PY'
import json, pathlib, sys
p = pathlib.Path
target = p.cwd() / 'tools/gmsvgaps/board_snapshot_test.go'
if target.exists():
    raise RuntimeError('overlay target exists')
(p(sys.argv[2])/'overlay.json').write_text(json.dumps({'Replace':{str(target):sys.argv[1]+'/snapshot.go.txt'}}))
PY
go test -count=1 -overlay "$out/overlay.json" -run '^TestVersionBoardSnapshot$' ./tools/gmsvgaps |tee "$out/test.log"
grep -q '^ok' "$out/test.log"
go build -o "$out/gaps" ./tools/gmsvgaps
for t in catalog manuals exchanges dispatch; do
    flag=("-$t")
    if [[ $t == dispatch ]];then flag=();fi
    "$out/gaps" -data "$BOARD_GAME" -code "$root/docs/gmsv-code" -runtime "$BOARD_REF" "${flag[@]}" >"$out/$t.tsv" 2>"$out/$t.log"
done
go run ./tools/petskilldiff -all -data "$BOARD_GAME" -ref "$BOARD_REF" >"$out/templates.csv" 2>"$out/templates.log"
python3 "$tool/seal.py" finish collect "$root" "$release" "$out"
