"""Observe one natural isolated replay with the interruption overlay."""

from contextlib import closing
import json
from pathlib import Path
import shutil
import signal
import sqlite3
import sys
import time

from ledger_interrupts import reconcile_run

# Load the existing executor helpers without writing into its directory.
sys.dont_write_bytecode = True
sys.path.append(str(Path(sys.argv[1]).resolve(strict=True)))
from replay import InvalidRun, SHUTDOWN, interrupt, snapshot_pending, start, stop_all, write_json


def sample(run, *, required=False):
    try:
        report = json.loads((run / "status.json").read_text())
    except FileNotFoundError:
        if required:
            raise InvalidRun("missing final status") from None
        return None
    lines = report["lines"]
    if len(lines) != 1:
        raise InvalidRun("expected one isolated line")
    line = lines[0]
    if (line["humans"], line["speed"], line["roster_size"], line["work_ledger"]["mode"]) != (0, 1, 16, "on"):
        raise InvalidRun("unexpected humans, speed, roster or ledger mode")
    return report["updated"], line


def observe(executor, run, data, seconds):
    env = {"PATH": "/usr/bin:/bin", "TZ": "UTC", "LANG": "C.UTF-8", "HOME": str(run)}
    resources = executor / "resources"
    shutil.copyfile(resources / "baseline-config.yaml", run / "config.yaml")
    config = {
        "addr": "127.0.0.1:0", "db": "world.db", "assets": str(run / "assets"),
        "data": str(data / "gamedata"), "client": str(data / "client"),
        "fishingAreaData": str(data / "ok-gmsv-data"), "professionData": str(data / "ok-gmsv-data"),
        "groups": [{"name": "Diagnostic", "lines": ["1"]}],
        "gms": [], "origins": [], "tlsCert": "", "tlsKey": "", "migratePetTemplateSkills": False,
    }
    (run / "config.local.yaml").write_text(json.dumps(config))
    restored = snapshot_pending(run)
    model = start([sys.executable, "-I", str(executor / "fakemodel.py"), "model.port", "model-calls.jsonl"],
                  run, env, "model.log")
    server = None
    try:
        portfile = run / "model.port"
        ready = time.monotonic() + 15
        while not portfile.exists():
            if model.poll() is not None or time.monotonic() >= ready:
                raise InvalidRun("loopback model did not start")
            time.sleep(0.1)
        port = int(portfile.read_text())
        server = start([str(run / "saserver")], run, {
            **env, "STONEAGE_AI_LEDGER": "on", "STONEAGE_AI_PLAYERS": "1",
            "STONEAGE_AI_UNIFIED_WORLD": "1", "STONEAGE_AI_RESIDENTS": "16",
            "STONEAGE_AI_RESIDENT_GOAL_SEGMENTS": "1",
            "STONEAGE_AI_PROVIDER": "local", "STONEAGE_AI_MODEL": "fake-deterministic",
            "STONEAGE_AI_LOCAL_URL": f"http://127.0.0.1:{port}/v1",
            "STONEAGE_AI_NATIVE_RESIDENT_SCRIPTS": str(resources / "script2-pilot.json"),
            "STONEAGE_AI_WORLD_STATUS": str(run / "status.json"),
        }, "server.log")
        deadline = time.monotonic() + seconds + 90
        first = latest = None
        samples = script_samples = 0
        while True:
            if time.monotonic() >= deadline or server.poll() is not None or model.poll() is not None:
                raise InvalidRun("observation deadline or unexpected process exit")
            current = sample(run)
            if current:
                stamp, line = current
                if abs(time.time() - stamp) > 15:
                    raise InvalidRun("stale world status")
                if latest is None or stamp > latest:
                    latest = stamp
                    if first is None:
                        first, first_ticks = stamp, line["ticks"]
                    samples += 1
                    script_samples += any(bool(resident.get("ActiveScript")) for resident in line["residents"])
                if stamp - first >= seconds and line["ticks"] > first_ticks:
                    break
            time.sleep(0.2)
        if stop_all([server], signal.SIGINT, 30) != [0]:
            raise InvalidRun("unclean diagnostic shutdown")
        final_stamp, final = sample(run, required=True)
        if final_stamp < latest:
            raise InvalidRun("final status regressed")
        ledger = final["work_ledger"]
        log_path = run / "server.log"
        shutdown = native_scripts = False
        with log_path.open(errors="replace") as log:
            for line in log:
                shutdown |= SHUTDOWN in line
                native_scripts |= "居民脚本程序已加载" in line and "script2-pilot.json" in line
                if "监听失败" in line:
                    raise InvalidRun("listener failed")
        if not (shutdown and native_scripts):
            raise InvalidRun("missing clean shutdown or native library marker")
        with log_path.open(errors="replace") as log:
            diagnostic = reconcile_run(log, ledger, run)
        for suffix in ("-wal", "-journal"):
            journal = run / ("world.db" + suffix)
            if journal.exists() and journal.stat().st_size:
                raise InvalidRun("uncheckpointed journal")
        uri = (run / "world.db").as_uri() + "?mode=ro&immutable=1"
        with closing(sqlite3.connect(uri, uri=True)) as db:
            if db.execute("PRAGMA integrity_check").fetchall() != [("ok",)]:
                raise InvalidRun("SQLite integrity check failed")
        with (run / "model-calls.jsonl").open() as log:
            model_calls = sum(1 for _ in log)
        # sample() rejects every observed nonzero human count. Activity between polls is unknown.
        return {
            "mode": ledger["mode"], "residents": final["roster_size"], "humans_peak": 0,
            "observed_seconds": final_stamp - first, "status_samples": samples,
            "tick_delta": final["ticks"] - first_ticks, "active_script_samples": script_samples,
            "native_scripts_loaded": native_scripts, "loopback_model_calls": model_calls,
            "restored_resume_entries": restored, "server_exit": 0, "copy_integrity": "ok",
            "ledger": ledger, **diagnostic,
        }
    finally:
        stop_all([server] if server else [], signal.SIGINT, 5)
        stop_all([model], signal.SIGTERM, 5)


def main():
    executor, run, data = (Path(arg).resolve(strict=True) for arg in sys.argv[1:4])
    seconds = int(sys.argv[4])
    signal.signal(signal.SIGTERM, interrupt)
    signal.signal(signal.SIGINT, interrupt)
    report = observe(executor, run, data, seconds)
    report.update(source_server_sha256=sys.argv[5], saserver_sha256=sys.argv[6])
    write_json(run / "aggregate.json", report)


if __name__ == "__main__":
    main()
