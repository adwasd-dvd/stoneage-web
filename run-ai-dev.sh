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
rules:
  sharedGroundPets: true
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
if [[ -f ../../docs/玩家资料库.md ]]; then
    export STONEAGE_AI_RESIDENT_GUIDE="${STONEAGE_AI_RESIDENT_GUIDE:-../../docs/玩家资料库.md}"
fi
if [[ -f ../../docs/居民流程/居民脚本攻略.md ]]; then
    export STONEAGE_AI_RESIDENT_SCRIPT_GUIDE="${STONEAGE_AI_RESIDENT_SCRIPT_GUIDE:-../../docs/居民流程/居民脚本攻略.md}"
fi
if [[ -f ../../docs/居民流程/脚本索引.json ]]; then
    export STONEAGE_AI_RESIDENT_SCRIPT_CATALOG="${STONEAGE_AI_RESIDENT_SCRIPT_CATALOG:-../../docs/居民流程/脚本索引.json}"
fi
if [[ -z "${STONEAGE_AI_RESIDENT_SCRIPTS:-}" && -z "${STONEAGE_AI_NATIVE_RESIDENT_SCRIPTS:-}" ]]; then
    if [[ -f resident-script-library.json ]]; then
        export STONEAGE_AI_NATIVE_RESIDENT_SCRIPTS="$PWD/resident-script-library.json"
    elif [[ -f ../../docs/居民流程/原生脚本库.json ]]; then
        export STONEAGE_AI_NATIVE_RESIDENT_SCRIPTS=../../docs/居民流程/原生脚本库.json
    fi
fi
if [[ -f ../../docs/居民流程/居民脚本程序.json ]]; then
    export STONEAGE_AI_RESIDENT_SCRIPTS="${STONEAGE_AI_RESIDENT_SCRIPTS:-../../docs/居民流程/居民脚本程序.json}"
fi
if [[ -f unified-world ]]; then
    if (( $# == 0 )); then
        exec 8>resident-world.lock
        flock -n 8
        if [[ -f resident-name-rollout.json ]]; then
            grep -Eq '^db:[[:space:]]+saserver-ai\.db[[:space:]]*$' config.local.yaml
            python3 ops/apply-resident-names.py saserver-ai.db resident-name-rollout.json
            mv -- resident-name-rollout.json resident-name-rollout.applied.json
        fi
        for rollout in resident-balance-rollout resident-cash-grant resident-trial-rollout resident-recovery-rollout resident-relief-rollout; do
            if [[ ! -f "$rollout.json" ]]; then
                continue
            fi
            grep -Eq '^db:[[:space:]]+saserver-ai\.db[[:space:]]*$' config.local.yaml
            python3 ops/apply-resident-balance.py saserver-ai.db "$rollout.json"
            mv -- "$rollout.json" "$rollout.applied.json"
        done
    fi
    export STONEAGE_AI_UNIFIED_WORLD=1
    export STONEAGE_AI_RESIDENTS="${STONEAGE_AI_RESIDENTS:-16}"
    export STONEAGE_AI_WORLD_STATUS="$PWD/resident-world.json"
fi
exec ./saserver-ai "$@"
