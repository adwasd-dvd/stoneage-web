#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
release="${STONEAGE_RELEASE_DIR:-}"
if [[ -z "$release" ]]; then
    if [[ -f ../original/saserver-v0.2.3-linux-amd64/assets/manifest.json ]]; then
        release=../original/saserver-v0.2.3-linux-amd64
    else
        release=.
    fi
fi
if [[ ! -f "$release/assets/manifest.json" || ! -f "$release/client/index.html" || ! -d "$release/gamedata" ]]; then
    printf '找不到完整的游戏资源：%s。请使用包含 assets、client 与 gamedata 的完整检出，或设置 STONEAGE_RELEASE_DIR。\n' "$release" >&2
    exit 1
fi
release=$(cd -- "$release" && pwd -P)

build_server=1
if [[ "${1:-}" == --no-build ]]; then
    build_server=0
    shift
    if [[ ! -x .local/saserver-ai ]]; then
        printf '需要先运行 bash run-ai-dev.sh 编译开发服。\n' >&2
        exit 1
    fi
elif [[ "$release" == "$(pwd -P)" && -f client/build.mjs ]]; then
    node client/build.mjs
fi
if [[ ! -f "$release/client/dist/main.js" ]]; then
    printf '客户端尚未构建：%s/client/dist/main.js\n' "$release" >&2
    exit 1
fi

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
if [[ "$build_server" == 1 ]]; then
    (cd server && "${GO_BIN:-go}" build -trimpath -o ../.local/saserver-ai ./cmd/saserver)
fi
cd .local
if [[ ! -v STONEAGE_AI_MODEL && -f ai-model ]]; then
    export STONEAGE_AI_MODEL="$(<ai-model)"
fi
export STONEAGE_AI_PLAYERS="${STONEAGE_AI_PLAYERS:-1}"
export STONEAGE_AI_TRAIL="${STONEAGE_AI_TRAIL:-1}"
exec ./saserver-ai "$@"
