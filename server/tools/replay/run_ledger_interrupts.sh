#!/usr/bin/env bash
set -euo pipefail
umask 077
run=$(cd -- "$1" && pwd)
baseline=$(cd -- "$2" && pwd)
executor=$(cd -- "$3" && pwd)
seconds=${4:-1202}
cd "$run"
exec 9>"$HOME/.issue-615-pair.lock"
flock -w 600 9
for slot in 1 2 3; do
    exec {lease}>"$HOME/.suite.lock.$slot"
    flock -w 600 "$lease"
done
available=$(df -Pk . | awk 'NR == 2 {print $4}')
(( available >= 40 * 1024 * 1024 ))
check_resources() {
    (cd "$executor/resources" && sha256sum --check --status "$executor/resources.sha256")
    (cd "$HOME/data" && sha256sum --check --status "$executor/data.sha256")
}
check_resources

source_db="$baseline/world/seed.db"
test "$(<"$baseline/phase")" = closed-and-integrity-checked
test -f "$source_db" && test ! -L "$source_db"
for suffix in -wal -shm -journal; do
    test ! -e "$source_db$suffix"
done
read -r seed_hash _ < "$baseline/snapshot.sha256"
test "$seed_hash" = 0113d024b11b2a9257a67a61f5c11985d86c78e97043b6fbb1f7d23f83a9a6c2
test ! -e world.db
cp -- "$source_db" world.db
chmod u+w world.db
printf '%s  %s\n' "$seed_hash" world.db | sha256sum --check --status

source_digest() {
    tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner --format=gnu -cf - source/server | sha256sum | cut -d' ' -f1
}
source_hash=$(source_digest)
mkdir tmp
export PATH="$HOME/toolchain/go/bin:$PATH"
export TMPDIR="$run/tmp" GOCACHE="$HOME/.cache/go-build" GOMODCACHE="$HOME/go/pkg/mod"
export GOPROXY=off GOTOOLCHAIN=local GOFLAGS=-mod=mod
(
    cd source/server
    python3 -B tools/replay/ledger_interrupts.py overlay "$run/overlay"
    gofmt -w "$run"/overlay/*.go
    go build -trimpath -overlay="$run/overlay/overlay.json" -o "$run/saserver" ./cmd/saserver
)
test "$source_hash" = "$(source_digest)"
binary_hash=$(sha256sum saserver | cut -d' ' -f1)
python3 -B source/server/tools/replay/run_ledger_interrupts.py "$executor" "$run" "$HOME/data" "$seconds" "$source_hash" "$binary_hash"
printf '%s  %s\n' "$binary_hash" saserver | sha256sum --check --status
check_resources
printf '%s  %s\n' "$seed_hash" "$source_db" | sha256sum --check --status
touch verified
