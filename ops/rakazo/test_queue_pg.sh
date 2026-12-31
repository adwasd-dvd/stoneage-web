#!/usr/bin/env bash
# No bind mounts, production network, external databases, or published ports.
set -euo pipefail
cd "$(dirname "$0")"
: "${1:?supply the path of upstream chat-wait.ts}"
encoded=$(python3 -IB worker_patch.py < "$1" | base64 -w0)
cid=$(docker run --pull=never --rm -d --network none --read-only --tmpfs /tmp:rw,nosuid,noexec,size=160m --tmpfs /var/lib/postgresql/data:rw,size=8m --user 999:999 --cap-drop ALL --memory=384m --cpus=.5 --security-opt no-new-privileges --entrypoint sh sha256:e17e86066e5ef83e0952a9347f5c792b7ece00972e2aa787a6986f471b3dd3d5 -ec 'initdb -D /tmp/queue -A trust --no-sync >/dev/null; exec timeout 80 postgres -D /tmp/queue -k /tmp -h 127.0.0.1 -p 55439 -c shared_buffers=12MB')
trap 'docker stop -t 5 "$cid" >/dev/null' EXIT
for i in $(seq 1 15);do if docker exec "$cid" pg_isready -q -h /tmp -p 55439;then break;fi;sleep 1;done
docker exec -i "$cid" psql -qX -h /tmp -p 55439 -U postgres -v ON_ERROR_STOP=1 <<'SQL'
CREATE DATABASE queue_fixture;
\connect queue_fixture
CREATE TABLE threads(id text PRIMARY KEY);
CREATE TABLE routines(id text PRIMARY KEY, "inChat" boolean);
CREATE TABLE attempts(id text PRIMARY KEY,"runId" text);
CREATE TABLE runs(id text PRIMARY KEY,"threadId" text,"botId" text,trigger text,status text,"createdAt" timestamp,"startedAt" timestamp,"wakeAt" timestamp,"clientNonce" text,"retryOfRunId" text,"routineId" text,"updatedAt" timestamp);
SQL
net=container:$cid
docker run --pull=never --rm -i --read-only --tmpfs /tmp:rw,noexec,nosuid,size=32m --cap-drop ALL --security-opt no-new-privileges --user 1000:1000 --cpus=.5 --memory=512m -w /app/packages/db -e QUEUE_TS="$encoded" --entrypoint node --network "${net:-none}" sha256:e4a433173a050c1fad8f9393c08968ce21e2ded4ccd87d0396ae3affe77fb4ab --input-type=module - <test_queue_pg.mjs
