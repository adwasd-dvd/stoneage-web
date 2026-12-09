#!/usr/bin/env bash
# 扫描已加入 git 的文件（暂存区内容），找疑似密钥、令牌和本机绝对路径。
# 只依赖 bash 与 git。发现问题时只打印“文件:行号 规则名”，不打印命中的内容，
# 免得在公开的 CI 日志里再泄漏一次。
#
# 用法：bash scripts/check-secrets.sh        （在仓库任意目录执行）
# 误报：在 scripts/check-secrets.allow 里加一行 ERE，匹配“路径:内容”即可放行。
set -euo pipefail

root=$(git rev-parse --show-toplevel)
cd -- "$root"
allow=scripts/check-secrets.allow
self=scripts/check-secrets.sh

# 规则名|ERE（POSIX 扩展正则，交给 git grep -E）
rules=(
  'anthropic-or-openai-key|sk-(ant-|proj-)?[A-Za-z0-9_-]{20,}'
  'github-token|gh[pousr]_[A-Za-z0-9]{30,}'
  'github-fine-grained-token|github_pat_[A-Za-z0-9_]{30,}'
  'aws-access-key|(AKIA|ASIA)[0-9A-Z]{16}'
  'google-api-key|AIza[0-9A-Za-z_-]{35}'
  'slack-token|xox[abprs]-[A-Za-z0-9-]{10,}'
  'private-key|-----BEGIN ([A-Z0-9]+ )*PRIVATE KEY'
  'jwt|eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.'
  'bearer-token|[Bb]earer[[:space:]]+[A-Za-z0-9._~+/-]{20,}'
  'credential-assignment|([Aa][Pp][Ii][_-]?[Kk][Ee][Yy]|[Ss][Ee][Cc][Rr][Ee][Tt]|[Tt][Oo][Kk][Ee][Nn]|[Pp][Aa][Ss][Ss][Ww]([Oo][Rr])?[Dd])[A-Za-z_]*["'\'']?[[:space:]]*[:=]+[[:space:]]*["'\''][A-Za-z0-9/+_.=-]{20,}["'\'']'
  'unix-home-path|/(home|Users)/[A-Za-z_][A-Za-z0-9_.-]*/'
  'windows-home-path|[A-Za-z]:\\+Users\\+[A-Za-z]'
)

# 不该进 git 的文件名（与 .gitignore 对应）
bad_names='(^|/)\.env($|\.)|\.(pem|key|p12|pfx)$|(^|/)id_(rsa|dsa|ecdsa|ed25519)(\.pub)?$|(^|/)config\.local\.yaml$|(^|/)secrets?([._/-]|$)|(^|/)\.local/|\.(db|db-wal|db-shm|sqlite3?)$'
good_names='(^|/)\.env\.example$'

patterns=""
if [[ -f $allow ]]; then
  patterns=$(grep -vE '^[[:space:]]*(#|$)' "$allow" || true)
fi

# 读入 git grep 的“路径:行号:内容”，去掉允许清单（匹配“路径:内容”）放行的行
allowed() {
  local hit key
  while IFS= read -r hit; do
    key="${hit%%:*}:${hit#*:*:}"
    if [[ -n $patterns ]] && grep -qE -e "$patterns" <<<"$key"; then
      continue
    fi
    printf '%s\n' "$hit"
  done
}

found=0
for rule in "${rules[@]}"; do
  name=${rule%%|*}
  re=${rule#*|}
  hits=$(git -c core.quotePath=false grep --cached -nIE -e "$re" -- . ":(exclude)$self" ":(exclude)$allow" | allowed || true)
  if [[ -n $hits ]]; then
    while IFS= read -r hit; do
      printf '%s  %s\n' "$(cut -d: -f1,2 <<<"$hit")" "$name"
    done <<<"$hits"
    found=1
  fi
done

names=$(git -c core.quotePath=false ls-files --cached | grep -E "$bad_names" | grep -vE "$good_names" || true)
if [[ -n $names ]]; then
  while IFS= read -r path; do
    printf '%s  tracked-sensitive-file\n' "$path"
  done <<<"$names"
  found=1
fi

if [[ $found == 1 ]]; then
  printf '\n发现疑似密钥、令牌、本机路径或不该提交的文件（上面只列位置，不显示内容）。\n' >&2
  printf '请移出仓库，改用环境变量或 .local/、config.local.yaml 等不进 git 的本机文件。\n' >&2
  printf '确认是测试占位等误报时，在 %s 里加一行允许规则。\n' "$allow" >&2
  exit 1
fi
printf 'check-secrets: 未发现疑似密钥或本机路径。\n'
