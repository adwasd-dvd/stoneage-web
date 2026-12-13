import collections
from contextlib import closing
import datetime
import hashlib
import json
import os
import re
import pathlib
import shutil
import socket
import sqlite3
import subprocess
import argparse
import signal
import tempfile
import time
import urllib.request

import yaml

def stop_on_signal(signum, _frame):
    raise SystemExit(128 + signum)


def main():
    parser = argparse.ArgumentParser(description="Compare two isolated saved-world replays.")
    for name in ("release", "replica", "template", "live", "reference"):
        parser.add_argument(name, type=lambda value: pathlib.Path(value).resolve())
    args = parser.parse_args()
    release, replica, template, live, reference = (
        args.release, args.replica, args.template, args.live, args.reference
    )
    signal.signal(signal.SIGTERM, stop_on_signal)
    with tempfile.TemporaryDirectory(prefix="saved-world-db-", dir=replica) as directory:
        scratch = pathlib.Path(directory)
        with reference.open() as stream:
            fixed = set(json.loads(stream.readline())["fixed"])
        priority = (release / "observation-priority").read_text().strip()
        base = scratch / "initial.db"
        with (
            closing(sqlite3.connect(live.as_uri() + "?mode=ro", uri=True, timeout=2)) as source,
            closing(sqlite3.connect(base)) as dest,
        ):
            source.backup(dest, pages=-1)
            assert dest.execute("pragma quick_check(1)").fetchone() == ("ok",)
        with base.open("rb") as stream:
            recorded = hashlib.file_digest(stream, "sha256").hexdigest()
        (replica / "initial.sha256").write_text(recorded + "\n")
        children = []
        cfg = yaml.safe_load(template.read_text())
        ports = []
        for _ in range(2):
            sock = socket.socket()
            sock.bind(("127.0.0.1", 0))
            ports.append(sock)
        layouts = {}
        for (label, binary), sock in zip((("control", "rollback"), ("candidate", "candidate")), ports):
            dest = replica / label
            dest.mkdir()
            local_db = scratch / (label + "-isolated.db")
            shutil.copyfile(base, local_db)
            address = sock.getsockname()[1]
            config = dict(cfg, addr=f"127.0.0.1:{address}", db=str(local_db))
            (dest / "config.yaml").write_text(yaml.safe_dump(config, allow_unicode=True))
            layouts[label] = (dest, address, local_db, binary)
        for sock in ports:
            sock.close()

        def saves(db):
            profiles = {}
            with closing(sqlite3.connect(db.as_uri() + "?mode=ro", uri=True, timeout=0.6)) as conn:
                for key in fixed:
                    row = conn.execute("SELECT value FROM kv WHERE key=?", (key,)).fetchone()
                    if row:
                        state = json.loads(row[0])
                        pets = json.loads(state.get("Pets") or "{}")
                        slot = pets.get("battle", -1)
                        pet_slots = pets.get("pets") or []
                        pet = pet_slots[slot] if 0 <= slot < len(pet_slots) else None
                        fields = ("owner", "temp", "enemy", "getlv", "rank", "born", "ev")
                        identity = [pet.get(f) for f in fields] if pet else None
                        if pet and sum([x.get(f) for f in fields] == identity for x in pet_slots if x) == 1:
                            battle = [identity, pet.get("trans", 0), pet["lv"], pet["exp"]]
                        else:
                            battle = None
                        profiles[key] = {
                            "gold": state["Gold"], "completed": state["EndEvents"], "active": state["NowEvents"],
                            "floor": state["Floor"], "trial": [
                                [event.get("at", 0), event.get("seq", 0), event.get("text", "")]
                                for event in (state.get("aiHistory") or [])
                                if event.get("kind") == "阿布六楼短试练"
                            ], "xp": [state["Trans"], state["Level"], state["Exp"]], "pet": battle,
                        }
            return profiles

        initial = saves(base)
        by_hospital = {k for k,v in initial.items() if v["floor"] == 5105}
        ready = set()
        samples = collections.defaultdict(list)
        window = None
        last = {}
        started = time.monotonic()
        last_announce = started
        current = {}
        try:
            for label, (dest, address, local_db, binary) in layouts.items():
                env = {
                    "PATH": os.environ["PATH"],
                    "STONEAGE_AI_PLAYERS": "1", "STONEAGE_AI_UNIFIED_WORLD": "1", "STONEAGE_AI_RESIDENTS": "16",
                    "STONEAGE_AI_PRIORITY_RESIDENTS": priority, "STONEAGE_AI_WORLD_STATUS": str(dest / "status.json"),
                }
                with (dest / "server.log").open("w") as log:
                    children.append(subprocess.Popen(["nice", "-n", "8", str(release / binary)], cwd=dest, env=env, stdout=log, stderr=subprocess.STDOUT))
            while time.monotonic() - started < 780:
                if any(proc.poll() is not None for proc in children):
                    raise SystemExit("A paired world exited before sampling completed.")
                for label, (dest, address, local_db, _) in layouts.items():
                    if label not in ready:
                        try:
                            with urllib.request.urlopen(f"http://127.0.0.1:{address}/", timeout=1) as reply:
                                if reply.status == 200:
                                    ready.add(label)
                        except OSError:
                            continue
                    try:
                        state = json.loads((dest / "status.json").read_text())
                        line = state["lines"][0]
                    except (OSError, ValueError, IndexError):
                        continue
                    if time.time() - state["updated"] > 8:
                        continue
                    active = {r["Profile"]: r for r in line["residents"]}
                    if label=="candidate" and label in ready:
                        (release/"snapshot-boot-ok").write_text(datetime.datetime.now(datetime.timezone.utc).isoformat()+"\n")
                        if set(priority.split(",")) <= active.keys():
                            (release/"observation-admission-ok").write_text(str(state["updated"])+"\n")
                    current[label] = (state, line, active)
                if len(current)==2 and all(fixed <= r[2].keys() for r in current.values()) and window is None:
                    window = min(r[0]["updated"] for r in current.values())
                    print(f"Both isolated worlds loaded all {len(fixed)} fixed residents; shared initial snapshot and native line seed.", flush=True)
                if window:
                    for label, (state, line, active) in current.items():
                        if last.get(label)==state["updated"]:
                            continue
                        sample = {"time":state["updated"],"humans":line["humans"],"rules":line["rule_decisions"],
                                  "model":line["model_decisions"],"admitted":len(active),"waiting":sum(bool(r.get("TrainingWait")) for r in active.values()),
                                  "fixed":{k:{"floor":v["Floor"],"xp":[v["Trans"],v["Level"],v["Exp"]],"wait":bool(v.get("TrainingWait")),"abu":v["Floor"]==10006 and v["Goal"]=="阿布六楼短试练"} for k,v in active.items() if k in fixed}}
                        assert sample["humans"]==0
                        with (replica / (label+"-observations.jsonl")).open("a") as out:
                            out.write(json.dumps(sample)+"\n")
                        samples[label].append(sample)
                        last[label] = sample["time"]
                    if time.monotonic() - last_announce >= 60:
                        progress = {label: {"minutes": (v[-1]["time"]-window)//60,
                                             "hospital_out": sum(k in v[-1]["fixed"] and v[-1]["fixed"][k]["floor"] != 5105 for k in by_hospital)}
                                    for label,v in samples.items() if v}
                        print(json.dumps(progress),flush=True)
                        last_announce=time.monotonic()
                    if all(label in last and last[label]>=window+600 for label in layouts):
                        break
                time.sleep(5)
            if not window or any(label not in last or last[label] < window+600 for label in layouts):
                raise SystemExit("A full paired sample window was not obtained.")
            summary={}
            for label, (_, _, local_db, _) in layouts.items():
                results=saves(local_db)
                rows=samples[label]
                xp, battle, task=set(),set(),set()
                abu_admitted, abu_finished, abu_xp, abu_pet_xp = 0, 0, 0, 0
                for k in fixed & initial.keys() & results.keys():
                    a,b=initial[k],results[k]
                    if a["xp"] < b["xp"]: xp.add(k)
                    if a["pet"] and b["pet"] and a["pet"][0]==b["pet"][0] and a["pet"][1:] < b["pet"][1:]: battle.add(k)
                    if a["completed"] != b["completed"]: task.add(k)
                    receipts = [entry[2] for entry in b["trial"] if entry not in a["trial"]]
                    abu_admitted += sum("常规路线已复查" in row for row in receipts)
                    for row in receipts:
                        outcome = re.search(r"(\d+) 场，人物经验 \+(\d+)，出战宠经验 \+(\d+)", row)
                        if outcome:
                            abu_finished += 1
                            abu_xp += int(outcome[2])
                            abu_pet_xp += int(outcome[3])
                summary[label]={"seconds":rows[-1]["time"]-rows[0]["time"],"fixed":len(fixed),
                                "always_visible":len(set.intersection(*(set(r["fixed"]) for r in rows))),
                                "character_xp":len(xp),"active_pet_xp":len(battle),"quest_event_updates":len(task),
                                "measured_progress":len(xp|battle|task),"rules":rows[-1]["rules"]-rows[0]["rules"],
                                "model":rows[-1]["model"]-rows[0]["model"],"waiting_slots":sum(r["waiting"] for r in rows),
                                "admitted_slots":sum(r["admitted"] for r in rows),
                                "abu_admitted":abu_admitted, "abu_finished":abu_finished,
                                "abu_character_xp":abu_xp, "abu_pet_xp":abu_pet_xp,
                                "hospital_left":sum(k in results and results[k]["floor"]!=5105 for k in by_hospital)}
            (replica/"summary.json").write_text(json.dumps(summary,ensure_ascii=False)+"\n")
            print(json.dumps(summary,ensure_ascii=False),flush=True)
        finally:
            for proc in children:
                if proc.poll() is None:
                    proc.terminate()
            for proc in children:
                try:
                    proc.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()


if __name__ == "__main__":
    main()
