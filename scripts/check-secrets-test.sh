#!/usr/bin/env bash
# scripts/check-secrets.sh 的回归测试。在临时 git 仓库里跑扫描，检查三种退出码：
#   0 干净；1 发现疑似密钥；2 扫描命令本身出错（不能被当成“未发现”）。
# 出错的情况用一个假的 git 包装脚本制造：指定的子命令直接失败，其余转给真 git。
#
# 用法：bash scripts/check-secrets-test.sh
set -euo pipefail

here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
script=$here/check-secrets.sh
real_git=$(command -v git)

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

fail=0

# 建一个只含 check-secrets.sh 和给定文件的临时仓库（只 git add，不提交）
make_repo() {
  local dir=$1
  mkdir -p "$dir/scripts"
  "$real_git" init -q "$dir"
  cp -- "$script" "$dir/scripts/check-secrets.sh"
  printf 'hello\n' >"$dir/README.md"
  "$real_git" -C "$dir" add -A
}

# 假 git：参数里出现 $FAKE_GIT_FAIL 指定的子命令时报错退出，其余照常
fakebin=$work/fakebin
mkdir -p "$fakebin"
cat >"$fakebin/git" <<EOF
#!/usr/bin/env bash
for a in "\$@"; do
  if [[ -n \${FAKE_GIT_FAIL:-} && \$a == "\$FAKE_GIT_FAIL" ]]; then
    echo "fake git: forced \$a failure" >&2
    exit 128
  fi
done
exec "$real_git" "\$@"
EOF
chmod +x "$fakebin/git"

# expect <名称> <期望退出码> <目录> [环境变量...]
expect() {
  local name=$1 want=$2 dir=$3
  shift 3
  local rc=0 out
  out=$(cd -- "$dir" && env "$@" bash scripts/check-secrets.sh 2>&1) || rc=$?
  if [[ $rc == "$want" ]]; then
    printf 'ok   %s (exit %s)\n' "$name" "$rc"
  else
    printf 'FAIL %s: want exit %s, got %s\n%s\n' "$name" "$want" "$rc" "$out"
    fail=1
  fi
}

clean=$work/clean
make_repo "$clean"
expect "clean repo" 0 "$clean"

dirty=$work/dirty
make_repo "$dirty"
# 拼出一个假 GitHub 令牌，免得本文件自己被扫描命中
printf 'token=%s_%s\n' ghp "$(printf 'A%.0s' {1..36})" >"$dirty/leak.txt"
"$real_git" -C "$dirty" add leak.txt
expect "token found" 1 "$dirty"

expect "git grep error" 2 "$clean" PATH="$fakebin:$PATH" FAKE_GIT_FAIL=grep
expect "git grep error with hits" 2 "$dirty" PATH="$fakebin:$PATH" FAKE_GIT_FAIL=grep
expect "git ls-files error" 2 "$clean" PATH="$fakebin:$PATH" FAKE_GIT_FAIL=ls-files
expect "broken GIT_DIR" 2 "$clean" GIT_DIR="$work/no-such-git-dir"

notgit=$work/notgit
mkdir -p "$notgit/scripts"
cp -- "$script" "$notgit/scripts/check-secrets.sh"
expect "not a git repo" 2 "$notgit" GIT_CEILING_DIRECTORIES="$work"

badallow=$work/badallow
make_repo "$badallow"
printf '([unclosed\n' >"$badallow/scripts/check-secrets.allow"
"$real_git" -C "$badallow" add -A
expect "invalid allow regex" 2 "$badallow"

if [[ $fail != 0 ]]; then
  echo "check-secrets-test: 有用例失败" >&2
  exit 1
fi
echo "check-secrets-test: 全部通过"
