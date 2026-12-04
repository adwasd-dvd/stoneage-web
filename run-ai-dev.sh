#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
release="${STONEAGE_RELEASE_DIR:-../original/saserver-v0.2.3-linux-amd64}"
test -f "$release/assets/manifest.json"
test -f "$release/client/index.html"
test -d "$release/gamedata"
release=$(cd -- "$release" && pwd -P)

mkdir -p .local
cp config.yaml .local/config.yaml
for directory in assets client gamedata; do
    if [[ ! -e ".local/$directory" && ! -L ".local/$directory" ]]; then
        ln -s -- "$release/$directory" ".local/$directory"
    elif [[ ! -L ".local/$directory" || "$(readlink -- ".local/$directory")" != "$release/$directory" ]]; then
        printf '请检查 .local/%s，当前资源路径与指定的发布目录不同。\n' "$directory" >&2
        exit 1
    fi
done
if [[ ! -e .local/config.local.yaml ]]; then
    cat > .local/config.local.yaml <<'YAML'
addr: 127.0.0.1:8801
db: saserver-ai.db
groups:
  - name: AI 测试服
    lines: [测试线]
YAML
fi
if [[ "${1:-}" == --no-build ]]; then
    shift
else
    (cd server && "${GO_BIN:-go}" build -trimpath -o ../.local/saserver-ai ./cmd/saserver)
fi
cd .local
export STONEAGE_AI_PLAYERS="${STONEAGE_AI_PLAYERS:-1}"
export STONEAGE_AI_TRAIL="${STONEAGE_AI_TRAIL:-1}"
exec ./saserver-ai "$@"
