#!/usr/bin/env python3
import argparse
import os
from collections import deque
from contextlib import closing, contextmanager
from itertools import chain
import fcntl
import gzip
import importlib.util
from functools import lru_cache
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import math
from pathlib import Path
import re
import sqlite3
import subprocess
import sys
import threading
import time
from urllib.parse import parse_qs, urlsplit

HERE = Path(__file__).resolve().parent


def default_root():
    """Return the checkout whose .local holds the game database and runs.

    STONEAGE_ROOT wins. Otherwise a copy under <checkout>/.local/ops/dashboard
    keeps its old layout, and the tracked copy under <repo>/ops/dashboard
    uses the repository root.
    """
    configured = os.environ.get("STONEAGE_ROOT")
    if configured:
        return Path(configured).expanduser().resolve()
    if HERE.parents[1].name == ".local":
        return HERE.parents[2]
    return HERE.parents[1]


def set_root(root):
    global REPO, SIM
    REPO = Path(root).expanduser().resolve()
    SIM = REPO / ".local" / "simulation"


REPO = SIM = None
set_root(default_root())


@lru_cache(maxsize=4)
def _host_resources_module(path):
    spec = importlib.util.spec_from_file_location("host_resources", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def read_resources(path):
    """Host capacity from the simulation's own host_resources.py, if present.

    The module belongs to the untracked simulation runner, so load it from the
    configured root at call time and report nothing when it is missing.
    """
    module_path = SIM / "host_resources.py"
    if not module_path.is_file():
        return {}
    return _host_resources_module(str(module_path)).read_resources(path)
VERSIONS = {
    "guide": "https://99ds.com/guide",
    "quest_index": "https://data.shiqi.club/tasks/index.html",
    "pet_guide": "https://99ds.com/pets",
}
NAME = re.compile(r"^[A-Za-z0-9_-]{1,80}$")
RESIDENT_PROFILE = re.compile(r"ai-player:v1:[0-9]+:[A-Za-z0-9_-]{1,80}")
RESIDENT_TRADE_KINDS = ("摊位售出", "摊位买入", "交易")


def read_json(path, default=None):
    try:
        return json.loads(path.read_text())
    except (OSError, ValueError):
        return default


def read_lines(path, max_rows=30):
    try:
        with path.open("rb") as handle:
            handle.seek(0, 2)
            handle.seek(max(0, handle.tell() - 65536))
            rows = handle.read().splitlines()[-max_rows:]
    except OSError:
        return []
    values = []
    for row in rows:
        try:
            values.append(json.loads(row))
        except ValueError:
            continue
    return values


def lock_held(path):
    try:
        with path.open() as handle:
            try:
                fcntl.flock(handle, fcntl.LOCK_SH | fcntl.LOCK_NB)
                return False
            except BlockingIOError:
                return True
    except OSError:
        return False


def source_rules():
    world = REPO / "server/internal/world"
    fight = (world / "fight.go").read_text()
    rebirth = (world / "transmigration.go").read_text()

    def number(source, name):
        match = re.search(rf"^\s*{name}\s*=\s*(\d+)", source, re.M)
        return int(match.group(1)) if match else None

    required = re.search(r"transNeedEvents\s*=\s*\[\]int\{([\d,\s]+)\}", rebirth)
    return {
        "max_level": number(fight, "MaxLevel"), "min_rebirth_level": number(rebirth, "transMinLevel"),
        "max_rebirths": number(rebirth, "transMax"),
        "event_ids": [int(x) for x in required.group(1).split(",") if x.strip()] if required else [],
        "destination": "漆黑的洞窟地下 20 楼",
        "first_guardian": "地守护兽", "rebirth_level": 1, "references": VERSIONS,
    }


def campaign_list():
    items = []
    for root in (SIM / "campaigns").glob("*"):
        status_file = root / "status.json"
        s = read_json(status_file, {})
        if not s or s.get("target_rounds", 0) < 1000:
            continue
        s = dict(s)
        s["id"] = root.name
        s["updated"] = int(status_file.stat().st_mtime)
        if s.get("status") == "running" and not lock_held(root / "campaign.lock"):
            s["status"] = "interrupted"
        items.append(s)
    return sorted(items, key=lambda x: (x["status"] == "running", x["updated"]), reverse=True)


def checkpoints(root):
    dirs = sorted(root.glob("batch-*"), key=lambda p: int(p.name.removeprefix("batch-")))[-60:]
    paths = [directory / "checkpoint.json" for directory in dirs]
    series = []
    recent_residents = []
    histories = {}
    previous = {}
    for p in paths:
        record = read_json(p, {})
        sample = read_json(p.with_name("residents-1.json"), {})
        if not record or not sample:
            continue
        recent_residents = sample.get("Residents", [])
        for actor in recent_residents:
            profile = actor.get("Profile") or actor["Name"]
            history = histories.setdefault(profile, [])
            prior = previous.get(profile, {})
            at = {"round": record["end"]}
            level_from, level_to = actor.get("LevelFrom", 0), actor.get("LevelTo", 0)
            trans = actor.get("Transmigration", 0)
            old_tasks = prior.get("tasks", set())
            tasks = old_tasks | set(actor.get("CompletedQuests") or [])
            if not prior:
                text = f"最早保留的检查点 · Lv.{level_to} · {trans} 转"
                if actor.get("Map"):
                    text += " · " + actor["Map"]
                history.append(dict(at, kind="检查点", text=text))
            if prior and trans > prior["trans"]:
                history.append(dict(at, kind="转生", text=f"达到 {trans} 转"))
            elif level_to > level_from:
                history.append(dict(at, kind="升级", text=f"Lv.{level_from} → Lv.{level_to}"))
            if tasks - old_tasks:
                ids = "、".join(map(str, sorted(tasks - old_tasks)))
                history.append(dict(at, kind="任务", text=f"检查点记录完成编号 {ids}"))
            previous[profile] = {"trans": trans, "tasks": tasks}
        names = {actor["Name"]: actor.get("Profile") or actor["Name"] for actor in recent_residents}
        for interaction in sample.get("Interactions") or []:
            profile = names.get(interaction.get("Actor"))
            category = interaction.get("Category")
            if profile and category in {"经济", "交易", "组队", "互助", "NPC", "名片", "邮件", "仓库"}:
                text = interaction.get("Text")
                if text:
                    histories[profile].append({"round": interaction.get("Round", record["end"]),
                                               "kind": category, "text": text})
        series.append({
            "round": record["end"], "battles": sample.get("Battles", 0),
            "pet_battles": sum(r.get("PetBattleAppearances", 0) for r in recent_residents),
            "mounted_battles": sum(r.get("RiddenBattleAppearances", 0) for r in recent_residents),
            "max_level": max((r.get("LevelTo", 0) for r in recent_residents), default=0),
            "max_pet_level": max((r.get("PetLevelTo", 0) for r in recent_residents), default=0),
            "time": int(p.stat().st_mtime),
        })
    return series, recent_residents, {
        profile: sorted(history, key=lambda event: event["round"])[-40:]
        for profile, history in histories.items()
    }


def recent_tests():
    result = []
    for root in sorted((SIM / "runs").glob("*"), key=lambda p: p.stat().st_mtime, reverse=True):
        s = read_json(root / "summary.json")
        if not s:
            continue
        recent = s.get("tests", {})
        result.append({
            "id": root.name, "updated": int((root / "summary.json").stat().st_mtime),
            "passed": sum(x == "pass" for x in recent.values()),
            "failed": sum(x == "fail" for x in recent.values()),
            "skipped": sum(x == "skip" for x in recent.values()),
            "gaps": s.get("gaps", []), "decisions": read_lines(root / "decision-trajectories.jsonl", 10),
            "modelled": s.get("modeled_checkpoints", 0), "checkpoints": s.get("checkpoints", 0),
        })
        if len(result) == 8:
            break
    return result


def development_log():
    try:
        lines = subprocess.check_output(
            ["git", "log", "-6", "--format=%h%x09%ct%x09%s"],
            cwd=REPO, timeout=2, text=True, stderr=subprocess.DEVNULL
        ).splitlines()
        return [{"commit": parts[0], "time": int(parts[1]), "summary": parts[2]}
                for parts in (row.split("\t", 2) for row in lines) if len(parts) == 3]
    except (OSError, subprocess.SubprocessError, ValueError):
        return []


EQUIP_SLOTS = 9
BAG_SLOTS = 45
PET_SLOTS = 5
PROFILE_FIELDS = (
    "Vital", "Str", "Tgh", "Dex", "Points", "Earth", "Water", "Fire", "Wind",
    "Charm", "Luck", "Profession", "ProfessionLevel", "ProfessionPoints",
    "HP", "MP",
)


@lru_cache(maxsize=2)
def item_names(path, revision):
    names = {}
    try:
        lines = path.read_text(encoding="gbk", errors="replace").splitlines()
    except OSError:
        return names
    for line in lines:
        if line.lstrip().startswith("#"):
            continue
        columns = line.strip().split(",")
        if len(columns) >= 94 and columns[16].strip().isdigit():
            names.setdefault(int(columns[16]), columns[0])
    return names


def save_field(saved, key, kind):
    value = saved.get(key)
    if isinstance(value, str):
        if not value:
            return kind()
        try:
            value = json.loads(value)
        except ValueError:
            return None
    return value if isinstance(value, kind) else None


def combat_stats(vit, strength, toughness, dex):
    return (
        int((vit * 4 + strength + toughness + dex) * .01),
        int(strength * .01 + toughness * .01 * .1 + vit * .01 * .1 + dex * .01 * .05),
        int(toughness * .01 + strength * .01 * .1 + vit * .01 * .1 + dex * .01 * .05),
        int(dex * .01),
    )


def resident_profile(saved, names):
    profile = {key: saved[key] for key in PROFILE_FIELDS if type(saved.get(key)) is int}
    points = [profile.get(key) for key in ("Vital", "Str", "Tgh", "Dex")]
    if all(point is not None for point in points):
        vit, strength, toughness, dex = (point * 100 for point in points)
        remainder = saved.get("ToughRemainder")
        profile["BaseCombat"] = combat_stats(vit, strength, toughness + (remainder if type(remainder) is int else 0), dex)

    items = save_field(saved, "Items", list)
    if items is not None:
        slots = []
        for slot, item in enumerate(items[:EQUIP_SLOTS + BAG_SLOTS]):
            if not isinstance(item, dict) or type(item.get("id")) is not int:
                continue
            ident = item["id"]
            count = item.get("n")
            slots.append({"Slot": slot, "ID": ident, "Name": item.get("name") or names.get(ident),
                          "Count": max(1, count) if type(count) is int else 1, "Durability": item.get("dur")})
        profile["Equipment"] = [item for item in slots if item["Slot"] < EQUIP_SLOTS]
        profile["Backpack"] = [item for item in slots if item["Slot"] >= EQUIP_SLOTS]

    pets = save_field(saved, "Pets", dict)
    if pets is not None and isinstance(pets.get("pets", []), list):
        profile["Pets"] = []
        standby = pets.get("standby")
        standby = standby if type(standby) is int else 0
        for slot, pet in enumerate(pets.get("pets", [])[:PET_SLOTS]):
            if not isinstance(pet, dict):
                continue
            row = {"Slot": slot, "Name": pet.get("free") or pet.get("name") or "未命名宠物", "Species": pet.get("name"),
                   "Level": pet.get("lv"), "Transmigration": pet.get("trans", 0), "HP": pet.get("hp"),
                   "Battle": pets.get("battle") == slot, "Riding": pets.get("ride") == slot,
                   "Standby": bool(standby & (1 << slot)),
                   "Element": pet["attr"] if isinstance(pet.get("attr"), list) else None}
            base = [pet.get(key) for key in ("vit", "str", "tgh", "dex")]
            if all(type(value) is int for value in base):
                row["BaseCombat"] = combat_stats(*base)
            profile["Pets"].append(row)
    return profile


def human_interactions(score):
    """The daily peer counter covers trade and team events before scoring caps."""
    peers = score.get("peers")
    day = score.get("day")
    if not isinstance(peers, dict) or not isinstance(day, str) or not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}", day):
        return None
    counts = [n for key, n in peers.items() if re.fullmatch(r"human:[1-9][0-9]*", key)
              and type(n) is int and 0 < n < 2**31]
    return {"day": day, "characters": len(counts), "events": sum(counts)}


def exchange_receipts(ledger, names):
    """Last five settled exchanges, independent of offers and refusals in the event log."""
    entries = ledger.get("entries")
    if not isinstance(entries, list):
        return []
    receipts = []
    for entry in reversed(entries):
        if not isinstance(entry, dict) or entry.get("kind") not in ("item", "pet"):
            continue
        if not all(type(entry.get(k)) in (int, float) and abs(entry[k]) <= 2**53 - 1
                   for k in ("at", "id", "price", "before", "after")):
            continue
        if entry["price"] < 0 or entry["id"] <= 0 or not 0 < entry["at"] < 253402300800:
            continue
        receipt = {k: entry[k] for k in ("at", "kind", "price", "id", "before", "after")}
        for key in ("grade", "trigger", "decider"):
            if isinstance(entry.get(key), str):
                receipt[key] = entry[key]
        item_id = entry["id"] if entry["kind"] == "item" else entry.get("box")
        if type(item_id) is int and item_id in names:
            receipt["name"] = names[item_id]
        receipts.append(receipt)
        if len(receipts) == 5:
            break
    return receipts


def game_saves(path):
    """Read only AI profiles from the 8801 game's SQLite database."""
    if not path.is_file():
        return {"updated": None, "residents": []}
    fields = ("Name", "Floor", "X", "Y", "Level", "Trans", "Exp", "Gold", "Fame", "DP", "aiGoal", "aiMount",
              "aiTrainingRate", "aiTrainingScore", "aiTrainingPoints", "aiHelpPoints", "aiCareer", "aiFamilyName",
              "aiCareerProgress", "aiMarefiaPlan", "aiIntent", "aiDisposition", "aiLivelihood")
    now = int(time.time())
    table = REPO / ".local" / "gamedata" / "item" / "itemset6.txt"
    try:
        names = item_names(table, table.stat().st_mtime_ns)
    except OSError:
        names = {}
    try:
        with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True, timeout=0.25)) as db:
            residents = []
            for key, raw in db.execute("SELECT key,value FROM kv WHERE key GLOB 'ai-player:v1:*' ORDER BY key"):
                actor = json.loads(raw)
                if not isinstance(actor, dict):
                    continue
                resident = {field: actor.get(field) for field in fields}
                resident["MilestonePoints"] = sum((actor.get("aiMilestones") or {}).values())
                resident["TradePoints"] = (actor.get("aiTradeMerit") or {}).get("points", 0)
                ledger = actor.get("aiBehaviorLedger") or {}
                resident["BehaviorSpent"] = ledger.get("spent", 0)
                resident["BehaviorExchanges"] = ledger.get("counts") or {}
                resident["ExchangeReceipts"] = exchange_receipts(ledger, names)
                # Net of exchange spending (#531), matching the game's ranking score.
                resident["TotalPoints"] = ((resident["aiTrainingPoints"] or 0) + (resident["aiHelpPoints"] or 0)
                                           + resident["MilestonePoints"] + resident["TradePoints"]
                                           - resident["BehaviorSpent"])
                score = ledger.get("score")
                if score:
                    resident["HumanInteractions"] = human_interactions(score)
                    # Score v2 (#552): the balance starts at 500 each life.
                    resident["TotalPoints"] = (score.get("start", 0) + score.get("points", 0)
                                               - resident["BehaviorSpent"])
                    resident["ScoreBook"] = {"start": score.get("start", 0),
                                             "earned": score.get("earned", 0), "lost": score.get("lost", 0),
                                             "lastEarn": score.get("lastEarn"),
                                             "legacy": (score.get("legacy") or {}).get("net")}
                behavior = actor.get("aiBehaviorScore")
                if behavior is not None:
                    latest = behavior.get("latest") or {}
                    resident["BehaviorChange"] = latest.get("delta")
                    resident["BehaviorChangeAt"] = latest.get("at")
                    resident["BehaviorRate"] = sum(
                        entry["delta"] for entry in behavior.get("recent", []) if now - 300 < entry["at"] <= now
                    ) / 5
                resident["aiContactCount"] = len(actor.get("aiContacts") or {})
                resident["Profile"] = key
                resident["SavedProfile"] = resident_profile(actor, names)
                resident["History"] = actor.get("aiHistory") or []
                residents.append(resident)
        timestamps = [path.stat().st_mtime]
        try:
            wal = path.with_name(path.name + "-wal").stat()
            if wal.st_size > 0:
                timestamps.append(wal.st_mtime)
        except FileNotFoundError:
            pass
        return {"updated": int(max(timestamps)), "residents": residents}
    except (OSError, ValueError, sqlite3.Error):
        return {"updated": None, "residents": []}


def resident_trade_summary(events):
    summary = {"stall_sales": 0, "stall_income": 0, "stall_buys": 0, "stall_spent": 0,
               "direct_trades": 0, "events": []}
    for event in events:
        kind = event.get("kind")
        if kind not in RESIDENT_TRADE_KINDS:
            continue
        amount = event.get("goldDelta") or 0
        if kind == "摊位售出":
            summary["stall_sales"] += 1
            summary["stall_income"] += max(0, amount)
        elif kind == "摊位买入":
            summary["stall_buys"] += 1
            summary["stall_spent"] += max(0, -amount)
        else:
            summary["direct_trades"] += 1
        if len(summary["events"]) < 30:
            summary["events"].append(event)
    return summary


def life_marker(db, profile, generation):
    return db.execute(
        "SELECT MAX(seq) FROM ai_resident_history WHERE profile=? "
        "AND json_extract(event,'$.kind')='新生涯' AND json_extract(event,'$.text') LIKE ?",
        (profile, f"第 {generation} 生涯%"),
    ).fetchone()[0]


def resident_wallet(db, profile, actor, generation, lower=None, upper=None):
    conditions = ["profile=?"]
    args = [profile]
    if lower is not None:
        conditions.append("seq>=?")
        args.append(lower)
    if upper is not None:
        conditions.append("seq<=?")
        args.append(upper)
    history = "FROM ai_resident_history WHERE " + " AND ".join(conditions)
    delta = "CAST(json_extract(event, '$.goldDelta') AS INTEGER)"
    money = history + f" AND {delta} != 0"
    income, spent = db.execute(
        f"SELECT COALESCE(SUM(MAX({delta},0)),0), COALESCE(SUM(MAX(-{delta},0)),0) {money}",
        args,
    ).fetchone()
    first = db.execute(
        f"SELECT seq, CAST(json_extract(event,'$.goldBalance') AS INTEGER) {money} "
        "AND json_type(event,'$.goldBalance')='integer' ORDER BY seq LIMIT 1",
        args,
    ).fetchone()
    opening = None
    if first:
        accounted = db.execute(f"SELECT COALESCE(SUM({delta}),0) {money} AND seq<=?", (*args, first[0])).fetchone()[0]
        opening = first[1] - accounted
    trades = db.execute(
        f"SELECT event {history} AND json_extract(event,'$.kind') IN (?,?,?) ORDER BY seq DESC",
        (*args, *RESIDENT_TRADE_KINDS),
    )
    market = resident_trade_summary(json.loads(event) for event, in trades)
    if not market["events"] and upper is None:
        saved = [
            entry for entry in reversed(actor.get("aiHistory") or [])
            if lower is None or isinstance(entry.get("seq"), int) and entry["seq"] >= lower
        ]
        market = resident_trade_summary(saved)
    events = [json.loads(event) for event, in db.execute(
        f"SELECT event {money} ORDER BY seq DESC LIMIT 20", args,
    )]
    balance = actor.get("Gold")
    return {
        "generation": generation,
        "opening_balance": opening,
        "balance": balance,
        "unreconciled": balance - opening - income + spent if type(balance) is int and opening is not None else None,
        "income": income, "spent": spent, "events": events, "market": market,
    }


@contextmanager
def _history_source(path, profile):
    """Pin the actor and the history high water mark in one read transaction."""
    if not path.is_file():
        yield None
        return
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True, timeout=1)) as db:
        db.execute("BEGIN")
        row = db.execute("SELECT value FROM kv WHERE key=?", (profile,)).fetchone()
        if row is None:
            yield None
            return
        actor = json.loads(row[0])
        exists = db.execute("SELECT 1 FROM sqlite_master WHERE name='ai_resident_history' AND type='table'").fetchone()
        yield db, actor, bool(exists)


def game_history_archive(path, profile, money=False, *, story=False):
    with _history_source(path, profile) as source:
        if source is None:
            return None
        db, actor, exists = source
        if money:
            livelihood = actor.get("aiLivelihood") or {}
            generation = livelihood.get("generation")
            if type(generation) is not int or generation <= 0:
                generation = None
            if not exists:
                market = resident_trade_summary(reversed(actor.get("aiHistory") or []))
                return {"profile": profile, "generation": None, "balance": actor.get("Gold"),
                        "opening_balance": None, "unreconciled": None, "income": 0, "spent": 0,
                        "events": [], "market": market}
            lower = life_marker(db, profile, generation) if generation and generation > 1 else None
            confirmed = generation if generation == 1 or lower is not None else None
            wallet = resident_wallet(db, profile, actor, confirmed, lower=lower)
            wallet["profile"] = profile
            if lower is not None:
                previous = db.execute("SELECT value FROM kv WHERE key=?",
                                      (f"retired-resident:v1:{profile}:{generation-1}",)).fetchone()
                if previous:
                    previous_actor = json.loads(previous[0])
                    prev_lower = life_marker(db, profile, generation-1) if generation > 2 else None
                    if generation == 2 or prev_lower is not None:
                        past = resident_wallet(db, profile, previous_actor, generation-1,
                                               lower=prev_lower, upper=lower-1)
                        past.pop("events")
                        past["market"].pop("events")
                        wallet["previous"] = past
            return wallet
        rows = iter(db.execute("SELECT event FROM ai_resident_history WHERE profile=? ORDER BY seq",
                               (profile,))) if exists else iter(())
        first = next(rows, None)
        events = (json.loads(value) for value, in chain((first,), rows)) if first else actor.get("aiHistory") or []
        if story:
            return {"profile": profile, "has_archive": bool(first), **resident_story(events)}
        # Preserve the in-process API for callers that explicitly want a list.
        # HTTP downloads use history_download, never this materialization.
        return {"profile": profile, "name": actor.get("Name"), "source": "8801",
                "has_archive": bool(first), "events": list(events)}


def _history_chunks(db, profile, first, last, count, prefix):
    yield prefix
    left = count
    while left:
        # putAIProfile only appends higher sequence numbers. Bound each read
        # by the original maximum and release its cursor before socket I/O.
        page = db.execute(
            "SELECT seq,CAST(event AS BLOB) FROM ai_resident_history "
            "WHERE profile=? AND seq BETWEEN ? AND ? ORDER BY seq LIMIT 512",
            (profile, first, last),
        ).fetchall()
        if not page or len(page) > left:
            raise OSError("incomplete resident archive")
        first = page[-1][0] + 1
        yield (b"," if left != count else b"") + b",".join(value for _, value in page)
        left -= len(page)
    yield b"]}"


@contextmanager
def history_download(path, profile):
    """Yield the exact response length and iterator. Never spill history to disk."""
    with _history_source(path, profile) as source:
        if source is None:
            yield None
            return
        db, actor, exists = source
        header = {"profile": profile, "name": actor.get("Name"), "source": "8801"}
        count = 0
        if exists:
            first, last, count, size, valid = db.execute(
                "SELECT MIN(seq), MAX(seq), COUNT(*), SUM(length(CAST(event AS BLOB))), "
                "COUNT(CASE WHEN json_valid(event) THEN 1 END) "
                "FROM ai_resident_history WHERE profile=?", (profile,)
            ).fetchone()
            if valid != count:
                raise ValueError("invalid resident event")
        db.commit()
        if not count:
            data = json.dumps(dict(header, has_archive=False, events=actor.get("aiHistory") or []),
                              ensure_ascii=False, indent=2).encode()
            yield len(data), (data,)
            return
        prefix = json.dumps(dict(header, has_archive=True), ensure_ascii=False).encode()[:-1] + b', "events":['
        length = len(prefix) + size + count - 1 + 2
        yield length, _history_chunks(db, profile, first, last, count, prefix)


STORY_NOISE = {"打算", "补给", "治疗", "精灵续航", "整理背包", "路线补给", "练级开销", "石币流水", "练宠计划",
               "练级效率", "练级建议", "脚本生成", "战斗扣分", "揽货", "交货", "摆摊", "收摊"}
STORY_STUCK = {"脱困尝试", "脱困排查", "脚本卡关", "任务卡关", "危险练级点"}
STORY_SOCIAL = {"私信", "公开喊话", "组队", "互助", "练级分享"}
LEVEL_UP = re.compile(r"Lv\.(\d+)\s*→\s*Lv\.(\d+)")
REBIRTH = re.compile(r"第\s*(\d+)\s*(?:次转生|转)")
NET_GOLD = re.compile(r"净收益\s*([+-]?[\d,]+)\s*石币")


# Match only game-generated milestones. Generic summons, help and companion
# scoring can also be triggered by other residents. Never copy peer or chat text.
HUMAN_MILESTONES = {
    ("真人合作", "应真人召集，在论坛发帖求助回复药"): "aid_requested",
    ("真人合作", "真人队长的购药支援已到账"): "aid_funded",
    ("真人合作", "收到真人队长支援后买到回复药"): "aid_stocked",
    ("真人合作", "带着回复药加入真人队长的队伍"): "aid_joined",
    ("组队", "响应玩家邀请，加入练级队"): "joined",
    **{("组队", f"响应真人第 {tier} 级召集并在渔村入队"): "joined" for tier in range(1, 5)},
    ("学习", "跟随真人走过原生公共路线，获胜并得到经验后记入共用路线"): "learned",
    ("陪练回队", "原真人在等待期内再次召集，同一陪练回来会合"): "returned",
}


def resident_story(events):
    """Fold a resident's full history into a level curve and one summary per day."""
    curve, days, order = [], {}, []
    cooperation = {"counts": {}, "recent": []}
    trans = level = None
    pet = None
    rebirth = False
    last_at = day = None
    for event in events:
        at, kind, text = event.get("at") or 0, event.get("kind") or "", event.get("text") or ""
        action = HUMAN_MILESTONES.get((kind, text))
        if kind == "陪练生成" and re.fullmatch(r"为 Lv\.[0-9]+ 真人召集临时生成，用完收回", text):
            action = "created"
        if action:
            counts = cooperation["counts"]
            counts[action] = counts.get(action, 0) + 1
            cooperation["recent"].append({"at": at, "action": action})
            if len(cooperation["recent"]) > 10:
                cooperation["recent"].pop(0)
        if kind == "存档基线":
            m = re.search(r"Lv\.(\d+)\s*·\s*(\d+)\s*转", text)
            if m:
                level, trans = int(m[1]), int(m[2])
                curve.append([at, level, trans])
        elif kind == "升级":
            m = LEVEL_UP.search(text)
            if m:
                if level is not None and int(m[1]) != level:
                    curve.append([at, int(m[1]), trans or 0])
                level = int(m[2])
                curve.append([at, level, trans or 0])
        elif kind == "转生":
            m = REBIRTH.search(text)
            if m and int(m[1]) != trans:
                # Rebirth sends the character back to Lv.1: plot the drop at
                # the rebirth time, even before the next level-up arrives.
                trans, level = int(m[1]), 1
                curve.append([at, level, trans])
                rebirth = True
            else:
                rebirth = False
        if at != last_at:
            day = time.strftime("%Y-%m-%d", time.localtime(at))
            last_at = at
        if day not in days:
            order.append(day)
            days[day] = {"day": day, "levels": [], "rebirths": 0, "freight": 0, "freight_gold": 0, "sales": 0,
                         "stuck": 0, "stuck_reasons": {}, "social": 0, "places": [], "highlights": deque(maxlen=200),
                         "pet_swaps": 0, "pet": None}
        d = days[day]
        if kind == "升级" and curve:
            d["levels"].append(level)
        elif kind == "转生" and rebirth:
            d["rebirths"] += 1
            d["highlights"].append([at, kind, f"完成第 {trans} 次转生，等级从 Lv.1 重新开始"])
        elif kind == "货运结算":
            d["freight"] += 1
            m = NET_GOLD.search(text)
            if m:
                d["freight_gold"] += int(m[1].replace(",", ""))
        elif kind == "出售":
            d["sales"] += 1
        elif kind in STORY_STUCK:
            d["stuck"] += 1
            reason = re.sub(r"^脱困复查 \d+ 条不同结果 · ", "", text.split("｜")[-1].split("：")[-1])
            reason = re.sub(r" · 地图 .*$", "", reason)[:40]
            d["stuck_reasons"][reason] = d["stuck_reasons"].get(reason, 0) + 1
        elif kind in STORY_SOCIAL:
            d["social"] += 1
        elif kind == "路线完成":
            place = text.split(" · ")[0]
            if place not in d["places"]:
                d["places"].append(place)
        elif kind == "战宠":
            m = re.match(r"选\s*(\S+)\s*出战", text)
            if m and m[1] != pet:
                pet = m[1]
                d["pet_swaps"] += 1
                d["pet"] = re.split(r" · 实战估分|，按", text)[0]
        elif kind in {"捕获", "加点", "装备", "迁入", "转生准备", "成人礼准备", "骑乘", "挑战", "脚本结束"}:
            d["highlights"].append([at, kind, text])
    summary = []
    for day in order:
        d = days[day]
        d["stuck_reasons"] = sorted(d["stuck_reasons"].items(), key=lambda item: -item[1])[:3]
        d["highlights"] = list(d["highlights"])
        summary.append(d)
    cooperation["recent"].reverse()
    return {"curve": curve, "days": summary[::-1], "cooperation": cooperation}


WORK_REPO = "adwasd-dvd/stoneage-web"
WORK_RESEARCH = (6, 7, 8, 9)
WORK_LABELS = {"agent:claude", "agent:codex", "needs-owner", "needs-review:claude", "needs-review:codex"}


WORK_REFRESH_SECONDS = 180
WORK_DEADLINE_SECONDS = 25
WORK_APPROVAL = re.compile(r"^（(?:Claude|Codex)）所有者已批准")
_work_lock = threading.Lock()
_work_cache = {"at": 0.0, "data": None}


def work_gh(*args, deadline=None):
    remaining = 20 if deadline is None else deadline - time.monotonic()
    if remaining <= 1:
        raise subprocess.TimeoutExpired(["gh", *args], 0)
    return json.loads(subprocess.check_output(
        ["gh", *args], timeout=min(20, remaining), text=True, stderr=subprocess.DEVNULL,
        env={**os.environ, "GH_PROMPT_DISABLED": "1"}
    ) or "null")


def work_excerpt(text, limit=200):
    text = re.sub(r"\s+", " ", re.sub(r"[#*`>|_]+", " ", text or "")).strip()
    return text if len(text) <= limit else text[:limit - 1] + "…"


def work_author(text):
    text = (text or "").lstrip()
    if text.startswith("（Claude）"):
        return "claude"
    if text.startswith("（Codex）"):
        return "codex"
    return None


# Approval comments name their object as: （Claude）所有者已批准……（head `<sha>`……
WORK_APPROVED_HEAD = re.compile(r"^（(?:Claude|Codex)）所有者已批准[^\n]*?head\s*`([0-9a-f]{7,40})`")


def work_pr_approved(pr, approvals):
    """An owner approval counts only if its declared head is the PR's current head commit."""
    head = pr.get("headRefOid") or ""
    for body in approvals or ():
        match = WORK_APPROVED_HEAD.match(body.lstrip())
        if head and match and head.startswith(match[1]):
            return True
    return False


def work_pr_status(pr, approvals):
    labels = {label["name"] for label in pr.get("labels") or []}
    if pr.get("isDraft"):
        return "草稿"
    if "needs-review:codex" in labels:
        return "等 Codex 审"
    if "needs-review:claude" in labels:
        return "等 Claude 审"
    if work_pr_approved(pr, approvals):
        return "已批准待合并"
    if "needs-owner" in labels:
        return "审过了等你批准"
    if pr.get("reviews"):
        return "已审，待处理"
    return "未请求审核"


def summarize_work(prs, issues, merged, closed, comments, now):
    """Turn raw gh results into the owner's work board. comments maps number -> latest comment."""
    def item(entry, kind):
        number = entry["number"]
        labels = sorted(label["name"] for label in entry.get("labels") or [])
        comment = comments.get(number)
        agent = ("claude" if "agent:claude" in labels else "codex" if "agent:codex" in labels
                 else work_author(entry.get("title")) or work_author(entry.get("body")))
        out = {"number": number, "kind": kind, "title": entry.get("title", ""), "url": entry.get("url", ""),
               "labels": labels, "agent": agent, "updated": entry.get("updatedAt")}
        if comment:
            out["latest"] = {"at": comment.get("createdAt"), "by": work_author(comment.get("body")),
                             "text": work_excerpt(comment.get("body"))}
        if kind == "pr":
            out["status"] = work_pr_status(entry, comments.get(f"approvals:{number}"))
            out["head"] = (entry.get("headRefOid") or "")[:10]
        return out

    items = [item(pr, "pr") for pr in prs] + [
        item(issue, "issue") for issue in issues
        if WORK_LABELS & {label["name"] for label in issue.get("labels") or []} and issue["number"] not in WORK_RESEARCH
    ]
    owner = [i for i in items if "needs-owner" in i["labels"]]
    active = {"claude": [], "codex": []}
    for i in items:
        if i["agent"] in active:
            active[i["agent"]].append(i)
    # Same filter as unclaimed_url: open issues that neither agent has claimed.
    unclaimed = sum(1 for issue in issues
                    if not {label["name"] for label in issue.get("labels") or []} & {"agent:claude", "agent:codex"})
    done = sorted(
        [{"number": e["number"], "kind": "pr", "title": e.get("title", ""), "url": e.get("url", ""), "at": e.get("mergedAt")} for e in merged] +
        [{"number": e["number"], "kind": "issue", "title": e.get("title", ""), "url": e.get("url", ""), "at": e.get("closedAt")} for e in closed],
        key=lambda e: e["at"] or "", reverse=True)
    research = []
    for number in WORK_RESEARCH:
        comment = comments.get(number) or {}
        research.append({"number": number, "url": f"https://github.com/{WORK_REPO}/issues/{number}",
                         "title": comments.get(f"title:{number}", ""), "at": comment.get("createdAt"),
                         "text": work_excerpt(comment.get("body"), 240)})
    return {"updated": now, "owner": owner, "active": active, "unclaimed": unclaimed,
            "unclaimed_url": f"https://github.com/{WORK_REPO}/issues?q=is%3Aopen+-label%3Aagent%3Aclaude+-label%3Aagent%3Acodex",
            "done": done[:30], "research": research}


def work_latest_comments(numbers, deadline=None):
    fields = []
    for number in numbers:
        fields.append(f"n{number}: issueOrPullRequest(number: {int(number)}) {{"
                      " ... on Issue { title comments(last: 1) { nodes { body createdAt } } }"
                      " ... on PullRequest { title comments(last: 30) { nodes { body createdAt } } } }")
    owner, name = WORK_REPO.split("/")
    query = f'query {{ repository(owner: "{owner}", name: "{name}") {{ {" ".join(fields)} }} }}'
    result = work_gh("api", "graphql", "-f", "query=" + query, deadline=deadline)
    comments = {}
    for key, value in ((result or {}).get("data", {}).get("repository") or {}).items():
        if not value:
            continue
        number = int(key[1:])
        nodes = (value.get("comments") or {}).get("nodes") or []
        if nodes:
            comments[number] = nodes[-1]
            comments[f"approvals:{number}"] = [n.get("body") or "" for n in nodes if WORK_APPROVAL.match((n.get("body") or "").lstrip())]
        comments[f"title:{number}"] = value.get("title", "")
    return comments


def refresh_work_board():
    deadline = time.monotonic() + WORK_DEADLINE_SECONDS
    since = time.strftime("%Y-%m-%d", time.gmtime(time.time() - 7 * 86400))
    prs = work_gh("pr", "list", "-R", WORK_REPO, "--state", "open", "--limit", "100", "--json",
                  "number,title,body,url,isDraft,labels,headRefOid,updatedAt,reviews", deadline=deadline)
    issues = work_gh("issue", "list", "-R", WORK_REPO, "--state", "open", "--limit", "300", "--json",
                     "number,title,url,labels,updatedAt", deadline=deadline)
    merged = work_gh("pr", "list", "-R", WORK_REPO, "--state", "merged", "--search", f"merged:>={since}",
                     "--limit", "50", "--json", "number,title,url,mergedAt", deadline=deadline)
    closed = work_gh("issue", "list", "-R", WORK_REPO, "--state", "closed", "--search", f"closed:>={since}",
                     "--limit", "50", "--json", "number,title,url,closedAt", deadline=deadline)
    numbers = {*WORK_RESEARCH, *(pr["number"] for pr in prs)}
    numbers |= {i["number"] for i in issues if WORK_LABELS & {label["name"] for label in i.get("labels") or []}}
    comments = work_latest_comments(sorted(numbers), deadline=deadline)
    return summarize_work(prs, issues, merged, closed, comments, int(time.time()))


def work_board():
    """Serve cached data; at most one refresh runs, and concurrent requests reuse it."""
    now = time.monotonic()
    cached = _work_cache["data"]
    if cached is not None and now - _work_cache["at"] < WORK_REFRESH_SECONDS:
        return cached
    acquired = (_work_lock.acquire(timeout=WORK_DEADLINE_SECONDS + 2) if cached is None
                else _work_lock.acquire(blocking=False))
    if not acquired:
        return cached or {"error": "暂时读不到 GitHub 工单，稍后会自动重试"}
    try:
        if _work_cache["data"] is not None and time.monotonic() - _work_cache["at"] < WORK_REFRESH_SECONDS:
            return _work_cache["data"]
        try:
            data = refresh_work_board()
        except (OSError, subprocess.SubprocessError, ValueError, KeyError, TypeError):
            return _work_cache["data"] or {"error": "暂时读不到 GitHub 工单，稍后会自动重试"}
        _work_cache.update(at=time.monotonic(), data=data)
        return data
    finally:
        _work_lock.release()


def recent_life_lower(db, key, generation, start):
    """Return a verified lower bound for the latest 512-event window only."""
    if generation <= 1:
        return start
    # Always prefer the newest marker within the window. In particular a
    # previous incarnation may have left trades in these same 512 slots.
    def marker_between(lo, hi):
        return db.execute(
            "SELECT MAX(seq) FROM ai_resident_history WHERE profile=? AND seq BETWEEN ? AND ? "
            "AND json_extract(event,'$.kind')='新生涯' AND json_extract(event,'$.text') LIKE ?",
            (key, lo, hi, f"第 {generation} 生涯%"),
        ).fetchone()[0]

    lower = marker_between(start, start + 511)
    if lower is not None:
        return lower
    # A retirement snapshot is only a seek hint. Recheck the real marker
    # in the archive. A positive hit before the window proves all of it is
    # in this life. Missing/legacy evidence needs the original exact search.
    if start == 0:
        return None
    hint = None
    if db.execute("SELECT 1 FROM sqlite_master WHERE type='table' AND name='kv'").fetchone():
        hint = db.execute(
            "SELECT CASE WHEN json_valid(value) THEN json_extract(value,'$.aiHistory[#-1].seq') END "
            "FROM kv WHERE key=?", (f"retired-resident:v1:{key}:{generation-1}",)
        ).fetchone()
    if hint and type(hint[0]) is int and 0 <= hint[0] < start:
        if marker_between(hint[0], min(hint[0] + 1, start - 1)) is not None:
            return start
    lower = life_marker(db, key, generation)
    return max(lower, start) if lower is not None else None


@lru_cache(maxsize=4)
def recent_financial_archive(path, version, profiles, period):
    archived = {}
    if not path.is_file():
        return archived
    try:
        with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True, timeout=0.25)) as db:
            db.execute("BEGIN")
            for key, generation in profiles:
                latest = db.execute("SELECT MAX(seq) FROM ai_resident_history WHERE profile=?", (key,)).fetchone()[0]
                if latest is None:
                    continue
                lower = recent_life_lower(db, key, generation, max(0, latest - 511))
                if lower is None:
                    continue
                rows = db.execute(
                    "SELECT event FROM ai_resident_history WHERE profile=? AND seq BETWEEN ? AND ? "
                    "AND json_extract(event,'$.kind') IN (?,?,?,?) ORDER BY seq DESC",
                    (key, lower, latest, *RESIDENT_TRADE_KINDS, "货运结算"),
                )
                archived[key] = tuple(json.loads(event) for event, in rows)
    except (OSError, ValueError, sqlite3.Error):
        pass
    return archived


def resident_financial_interactions(path, residents):
    profiles = tuple(sorted(
        (actor["Profile"], (actor.get("aiLivelihood") or {}).get("generation") or 1) for actor in residents
    ))
    version = path.stat().st_ino if path.is_file() else 0
    archived = recent_financial_archive(path, version, profiles, int(time.time()) // 30)
    buckets = {"交易": [], "经济": []}
    for actor in residents:
        archive = archived.get(actor["Profile"], ())
        archived_sequences = {event.get("seq") for event in archive if event.get("seq") is not None}
        newer = [event for event in actor.get("History") or [] if event.get("seq") not in archived_sequences]
        for event in (*archive, *newer):
            kind = event.get("kind")
            if kind in RESIDENT_TRADE_KINDS:
                category = "交易"
            elif kind == "货运结算":
                category = "经济"
            else:
                continue
            if not isinstance(event.get("at"), int) or not event.get("text"):
                continue
            buckets[category].append({
                "Actor": actor["Name"], "Peer": event.get("peer") or "",
                "Text": event["text"], "At": event["at"], "Kind": kind,
                "Category": category, "Points": event.get("points") or 0,
            })
    return [row for rows in buckets.values()
            for row in sorted(rows, key=lambda row: row["At"], reverse=True)[:150]]


# Resident forum (BBS, #525). Residents post verified findings; humans only
# read them here. Posts are structured JSON in the game's kv table under
# bbs:post:<line>:<board>:<slot>; this page turns them into plain Chinese.
BBS_BOARDS = (
    ("train", "练级情报", "居民实测过的练级点：在哪里、适合几级、每分钟多少经验，以及别的居民照着去试的结果"),
    ("experience", "任务攻略", "这里只记录居民在原步骤使用补给道具后的背包变化。独立确认指历史记录，重载后需重新复验。"
     "仅凭这些记录无法判断模型是否采用攻略、任务是否推进。请先确认版本、地点和当前报价。"),
    ("trade", "交易公告板", "整组标价，仅供查询。请在游戏内交易，库存和价格以实际摊位为准。"),
    ("team", "组队", "成队时的地点、人数和等级。这里仅记录当时的队伍，无法确认当前是否仍在组队。"),
    ("help", "求助", "居民遇到任务卡点、挑战首领或缺药时的求助。独立实测只说明另一位居民通过了同一步。"),
    ("chat", "闲聊", "居民的练宠记录与任务筹款实测"),
)
BBS_RESULTS = {"good": ("效果相符", "mint"), "poor": ("效果偏低", "gold"), "fail": ("没有成功", "red")}
BBS_FRESH = 6 * 3600  # residents stop reading a post after this (residentBBSFresh)
BBS_PAGE = 60
BBS_RING = 120  # residentBBSRing in ai_resident_bbs.go


def bbs_number(value, digits=0):
    """Format a stored number; huge, infinite or invalid values show as 0."""
    if isinstance(value, bool):
        return "0"
    try:
        number = float(value)
    except (TypeError, ValueError, OverflowError):
        return "0"
    return f"{number:,.{digits}f}" if math.isfinite(number) and abs(number) < 1e15 else "0"


def bbs_int(value):
    """An integer from stored JSON, or 0 for anything else (corrupt rows)."""
    if isinstance(value, bool):
        return 0
    try:
        return int(value)
    except (TypeError, ValueError, OverflowError):
        return 0


def bbs_positive_rate(value):
    return type(value) in (float, int) and 0 < value < 1e15


def bbs_xp_text(row):
    paid = bbs_number(row.get("xpPerMinute"), 1).removesuffix(".0")
    base = row.get("baseXPPerMinute")
    if not bbs_positive_rate(base):
        return f"每分钟实得 {paid} 经验（缺基础记录，未验证）"
    reference = bbs_number(base, 1).removesuffix(".0")
    return f"每分钟基础 {reference} 经验，实得 {paid}"


def bbs_training_post(post, training, now):
    level = (f"Lv{training.get('levelMin')}" if training.get("levelMin") == training.get("levelMax")
             else f"Lv{training.get('levelMin')}–{training.get('levelMax')}")
    party = int(training.get("party") or 1)
    facts = [
        bbs_xp_text(training),
        f"{bbs_number(training.get('battles'))} 场战斗、{bbs_number(training.get('minutes'))} 分钟",
        "单人" if party <= 1 else f"{party} 人组队",
        f"宠物倒下 {training['petDowns']} 次" if training.get("petDowns") else "宠物没有倒下",
    ]
    if bbs_positive_rate(training.get("baseXPPerMinute")):
        facts.append("比较地点看基础经验，实得受服务器倍率、道具和装备影响")
        # Only explain measured differences. Never infer a specific item or
        # change the game's adoption result from these display thresholds.
        base, paid = training["baseXPPerMinute"], training.get("xpPerMinute")
        rows = post.get("adoptions")
        for row in rows if isinstance(rows, list) else []:
            if not isinstance(row, dict) or row.get("result") != "good":
                continue
            other, actual = row.get("baseXPPerMinute"), row.get("xpPerMinute")
            if not all(bbs_positive_rate(v) for v in (other, actual, paid)):
                continue
            if min(base, other) >= 0.8 * max(base, other) and max(paid, actual) >= 2 * min(paid, actual):
                facts.append("有居民复验时基础收益接近，实得却相差至少两倍。请先核对经验倍率、道具和装备。")
                break
    checked = 0
    pace = training.get("pace")
    if type(pace) is int and 0 < pace < 10000:
        facts.append("常速练级" if pace == 1 else f"练级速度 {pace} 倍")
        checks, readers = post.get("crossChecks"), post.get("readers")
        if isinstance(checks, dict) and bbs_positive_rate(training.get("baseXPPerMinute")):
            rates = [v for k, v in checks.items() if k != post.get("author")
                     and not (isinstance(readers, dict) and k in readers)]
            similar, lower, higher = (rates.count(k) for k in ("close", "lower", "higher"))
            checked = similar + lower + higher
            if checked:
                facts.append(f"顺路复验（不计采信） · 基础经验在原帖一半到两倍之间 {similar} 人，"
                             f"低于一半 {lower} 人，高于两倍 {higher} 人")
    monsters = [str(name) for name in training.get("monsters") or [] if name]
    if monsters:
        facts.append("遇到 " + "、".join(monsters[:3]))
    if bbs_int(training.get("fieldRuns")) > 0:
        facts.append(f"其中 {bbs_int(training.get('fieldRuns'))} 段是练级窗口外的野外连续战斗")
    return {
        "title": f"{training.get('floorName') or '未知地图'} ({training.get('x')},{training.get('y')}) · {level}",
        "facts": facts, "checked": checked,
        "stale": now - bbs_int(post.get("created")) >= BBS_FRESH,
    }


BBS_EVENT_TITLES = {
    "boss_help": "挑战{target}，请附近居民来帮忙",
    "supplies": "{target}用完了，请求补给",
    "pair": "组成 {party} 人练级队",
    "assembly": "组成 {party} 人练级队",
    "stall": "摆摊出售",
}


def bbs_trade(post, event, now):
    """Expose only public lot details. A deadline alone is no proof of availability."""
    state, until, created = event.get("stallState"), event.get("until"), post.get("created")
    if state not in ("open", "closed", "sold"):
        return None  # Older announcements do not track sales.
    lots = event.get("items")
    if (type(post.get("v")) is not int or post["v"] != 1 or type(created) is not int or not 0 < created <= now
            or type(until) is not int or not created < until < 1 << 40
            or not isinstance(lots, list) or not lots
            or not isinstance(event.get("floorName"), str)
            or any(type(event.get(k)) is not int or not 0 <= event[k] < 1 << 31 for k in ("floor", "x", "y"))
            or type(event.get("advertised", False)) is not bool):
        raise ValueError("invalid stall")
    items = []
    for lot in lots:
        if not isinstance(lot, dict):
            raise ValueError("invalid lot")
        item = bbs_tagged_fields(lot, ("name", "quantity", "price", "pet", "sold"))
        if (not isinstance(item.get("name"), str) or not item["name"].strip()
                or any(type(item.get(k)) is not int or not 0 < item[k] < 1 << 31 for k in ("price", "quantity"))
                or any(type(item.get(k, False)) is not bool for k in ("pet", "sold"))
                or (item.get("pet") and item["quantity"] != 1)):
            raise ValueError("invalid lot details")
        items.append(item)
    if (state == "sold") != all(item.get("sold") for item in items):
        raise ValueError("inconsistent sale result")
    if state == "open" and until <= now:
        state = "expired"
    return {"state": state, "advertised": event.get("advertised", False), "until": until,
            "place": event["floorName"] or f"地图 {event['floor']}", "x": event["x"], "y": event["y"],
            "items": items}


def bbs_event_post(post, event, now):
    """A help, team or trade post (#651): what the resident did, in Chinese."""
    kind = event.get("kind")
    template = BBS_EVENT_TITLES.get(kind if isinstance(kind, str) else "", "居民帖子")
    what = template.format(target=str(event.get("target") or "某物"), party=bbs_int(event.get("party")))
    place = f"{event.get('floorName') or '未知地图'} ({bbs_int(event.get('x'))},{bbs_int(event.get('y'))})"
    facts = [f"发帖时 Lv{bbs_int(event.get('level'))}"]
    if kind in ("pair", "assembly"):
        low, high = bbs_int(event.get("levelMin")), bbs_int(event.get("levelMax"))
        facts.append(f"队员 Lv{low}" if low == high else f"队员 Lv{low}–{high}")
    if kind == "supplies" and post.get("board") == "help":
        stage = event.get("aid", "")
        closed = event.get("aidClosed", False)
        until = event.get("until")
        # Only a valid ResidentBBSEvent deadline can invite a new transfer.
        valid_until = type(until) is int and 0 < until < 1 << 63
        if stage == "joined":
            status, text = "已带药入队", "收到队长支援后，买到回复药并回到队伍。"
        elif stage == "stocked":
            status, text = "已买到回复药", "已收到支援并买到药，还没有带药入队的记录。"
        elif stage == "funded":
            status, text = "已收到支援", "队长的支援已到账，还没有购药记录。"
        elif closed is True or (valid_until and until <= now):
            status, text = "求助已结束", "没有确认支援结果。"
        elif not valid_until or closed is not False or stage != "":
            status, text = "求助状态未知", "求助记录不完整，无法确认是否仍需支援。"
        else:
            status, text = "等待支援", "招募队长可以从辅助的队伍页确认支援。"
        return {"title": f"{place} · 回复药补给求助", "facts": facts,
                "stale": status != "等待支援", "event": True,
                "aidStatus": status, "summary": text}
    if kind == "stall" and post.get("board") == "trade":
        stall = bbs_trade(post, event, now)
        if stall:
            status = {"open": "在售", "closed": "已收摊", "sold": "已售罄", "expired": "公告已过期"}
            return {"title": f"{place} · {what}", "facts": facts, "event": True, "summary": "",
                    "recordStatus": status[stall["state"]], "stale": stall["state"] != "open", "stall": stall}
    items = event.get("items")
    for item in (items if isinstance(items, list) else [])[:5]:
        if isinstance(item, dict) and item.get("name"):
            facts.append(f"{'宠物 ' if item.get('pet') is True else ''}{item['name']} {bbs_number(item.get('price'))} 石币")
    until = event.get("until")
    valid = type(until) is int and bbs_int(post.get("created")) < until < 1 << 63
    stale = valid and until <= now
    status = "活动记录"
    if kind in ("pair", "assembly"):
        status = "成队记录"
    elif kind == "stall":
        status = ("公告已过期" if stale else "报价公示中") if valid else "摆摊记录"
        if post.get("board") == "trade":
            status, stale = "历史报价", True
    elif kind == "boss_help":
        status = ("求助已结束" if stale else "征集援手") if valid else "求助记录"
    return {"title": f"{place} · {what}", "facts": facts, "stale": stale,
            "recordStatus": status, "summary": "", "event": True}


def bbs_adoption(row):
    label, color = BBS_RESULTS.get(row.get("result"), ("结果未知", ""))
    return {
        "reader": str(row.get("readerName") or "某居民"), "at": bbs_int(row.get("at")),
        "result": label, "color": color,
        "text": (f"Lv{row.get('level')} 去试，{bbs_xp_text(row)}，"
                 f"{bbs_number(row.get('battles'))} 场" + (f"，宠物倒下 {row['petDowns']} 次" if row.get("petDowns") else "")),
    }


def bbs_experience_post(post, now):
    """Expose guide fields and aggregate outcomes from the anonymous board."""
    exp = post.get("experience")
    if not isinstance(exp, dict) or not isinstance(exp.get("key"), dict):
        raise ValueError("malformed experience guide")
    key = exp["key"]
    revision = key.get("revision")
    revision = revision[:12] if isinstance(revision, str) and re.fullmatch(r"[0-9a-f]{64}", revision) else "未知"
    # A witness reports the inventory delta at useitem. This includes
    # the first report and does not identify who followed a forum tip.
    # Coercion can invent witnesses or hide counterexamples. Skip the
    # malformed post before pagination and aggregation.
    consumed, unchanged = post.get("succeeded", 0), post.get("failed", 0)
    # The engine caps witnesses at residentBBSRing. Reload preserves
    # independent floors and overflow can add one non-consumption even
    # with a full set of successes, so never cap the sum.
    if any(type(n) is not int or not 0 <= n <= BBS_RING for n in (consumed, unchanged)):
        raise ValueError("invalid experience counts")
    # ResidentBBSPost.Created is an integer Unix timestamp. A coerced
    # timestamp could make an invalid guide look fresh and sort it first.
    created = post.get("created")
    if type(created) is not int or not 0 < created <= now:
        created = 0
    # supplyExperienceAt records a one-based step, a zero-based level band
    # and exactly one item in v1. Keep historical observations for invalid keys.
    def condition(field, minimum, maximum=(1 << 63) - 1):
        value = key.get(field)
        return value if type(value) is int and minimum <= value <= maximum else None

    step = condition("step", 1)
    count = condition("count", 1, 1)
    band = condition("levelBand", 0)
    # Names alone cannot distinguish maps or items with identical labels.
    # Check the serialized Go ints here, leaving catalog lookup to the engine.
    ids_valid = all(condition(field, -(1 << 63)) is not None for field in ("floor", "shopFloor", "item"))
    # Never stringify nested fields from an anonymous post.
    def guide_text(value):
        return value if isinstance(value, str) and value.strip() else None

    # Match the v1 cost range checked by game_knowledge.go before sharing a quote.
    low, high = exp.get("minCost"), exp.get("maxCost")
    cost_valid = type(low) is int and type(high) is int and 0 <= low <= high <= 10_000
    program = guide_text(key.get("program"))
    version = key.get("version")
    stale = (not created or now - created >= BBS_FRESH or
             type(version) is not int or version != 1 or revision == "未知")
    if stale:
        status = "攻略已过期或版本不可用"
    elif not ids_valid or not cost_valid or None in (program, step, count, band):
        stale = True
        status = "攻略适用条件不完整，暂不采信"
    elif unchanged >= 2:
        status = "多条记录显示数量未减少，暂不采信"
    elif unchanged and consumed:
        status = "有不同结果，请核对条件"
    elif unchanged or not consumed:
        status = "尚未确认消耗"
    elif exp.get("reliable") is True and consumed >= 2:
        status = "至少两名居民曾独立确认道具消耗"
    elif consumed == 1:
        status = "一次消耗记录，待复验"
    else:
        status = "待独立复验"
    step_text = f"第 {step} 步" if step is not None else "步号未知"
    levels = f"{5 * band + 1}–{5 * band + 5}" if band is not None else "未知"
    facts = [
        f"脚本 {program or '未知'} {step_text} · 版本 {revision}",
        f"{guide_text(exp.get('floorName')) or '未知地图'} · 样本等级 {levels}",
        f"在 {guide_text(exp.get('shopFloorName')) or '对应地图'} 的原生商店补给后，用于原任务",
    ]
    if ids_valid:
        facts.append(f"编号：任务地图 {key['floor']}、商店地图 {key['shopFloor']}、道具 {key['item']}")
    if cost_valid:
        facts.append(f"实测花费 {bbs_number(low)}–{bbs_number(high)} 石币")
        if low < high:
            facts.append("历史成交价不一，购买前请核对柜台报价")
    # addLedgerSupplyEvidence withholds PriorStep on either warning.
    # A price range cannot match any single current quote at both ends.
    if not stale and (unchanged or (consumed and low < high)):
        facts.append("台账规划只把这条攻略作为提醒，不作为补给推荐")
        if unchanged:
            facts.append("仅凭数量未减少无法判断任务成败")
    return {
        "id": bbs_int(post.get("id")), "line": bbs_int(post.get("line")), "created": created,
        "author": "匿名居民", "title": f"缺少 {guide_text(exp.get('itemName')) or '指定道具'} ×{count or '未知'}",
        "facts": facts,
        "stale": stale, "event": False, "experienceStatus": status, "adopted": 0,
        "results": {"good": 0, "poor": 0, "fail": 0},
        "supplyRecords": {"consumed": consumed, "unchanged": unchanged},
        "summary": f"道具已消耗 {consumed} 条，使用后数量未减少 {unchanged} 条", "adoptions": [],
    }


def bbs_event_fields(event):
    # ResidentBBSEvent tags match regardless of case. Check every spelling
    # before selecting a renderer, including a conflicting stall kind.
    if not isinstance(event, dict):
        return event
    pairs = getattr(event, "pairs", event.items())
    if any(k.casefold() in ("questhelp", "camp") or
           (k.casefold() == "kind" and v in ("mountPractice", "quest_help_v1")) for k, v in pairs):
        return bbs_tagged_fields(event, ("kind", "camp", "floorName", "target", "party", "questHelp", "until", "fare"))
    if any(k.casefold() == "kind" and v == "supplies" for k, v in pairs):
        return bbs_tagged_fields(event, ("kind", "aid", "aidClosed", "until", "floorName", "x", "y", "level"))
    if any(k.casefold() == "kind" and v == "stall" for k, v in pairs):
        return bbs_tagged_fields(event, ("kind", "stallState", "advertised", "until", "floorName",
                                         "floor", "x", "y", "level", "items", "fare"))
    return event


def bbs_tagged_fields(obj, fields):
    names = {field.casefold(): field for field in fields}
    result = {}
    for key, value in getattr(obj, "pairs", obj.items()):
        name = names.get(key.casefold())
        # Go folds one rune at a time, never a ligature into two letters.
        if name is None or len(key) != len(name):
            continue
        if name in result:
            raise ValueError("ambiguous forum field")
        result[name] = value
    return result


def bbs_guide_fields(exp):
    if not isinstance(exp, dict):
        raise ValueError("malformed experience guide")
    guide = bbs_tagged_fields(exp, ("key", "floorName", "shopFloorName", "itemName", "minCost", "maxCost", "reliable"))
    if isinstance(guide.get("key"), dict):
        guide["key"] = bbs_tagged_fields(guide["key"], (
            "version", "revision", "program", "floor", "levelBand", "step", "item", "count", "shopFloor"))
    return guide


@lru_cache(maxsize=4)
def bbs_quest_titles(path):
    """Resolve the native title locally. Do not display the request's text."""
    try:
        return {r["ID"]: r["Title"] for r in json.loads(path.read_text(encoding="utf-8"))
                if isinstance(r, dict) and isinstance(r.get("ID"), str) and isinstance(r.get("Title"), str)}
    except (OSError, ValueError, TypeError):
        return {}


def bbs_game_label(value, fallback):
    # The forum protocol has no field for public free text.
    return value if isinstance(value, str) and re.fullmatch(r"[一-鿿０-９0-9·（）]{1,24}", value) else fallback


def bbs_observation(post, event, now):
    kind, created = event.get("kind"), post.get("created")
    if (type(post.get("v")) is not int or post["v"] != 1 or type(created) is not int or not 0 < created <= now
            or post.get("training") is not None or post.get("experience") is not None or "fare" in event):
        raise ValueError("malformed forum observation")
    stale = now - created >= BBS_FRESH
    if kind == "mountPractice":
        if (post.get("board") != "chat" or not isinstance(event.get("camp"), dict) or "questHelp" in event
                or type(event.get("party")) is not int or event["party"] != 1):
            raise ValueError("malformed camp post")
        camp = bbs_tagged_fields(event["camp"], ("species", "from", "to"))
        start, end = camp.get("from"), camp.get("to")
        if (type(camp.get("species")) is not int or camp["species"] <= 0 or type(start) is not int
                or type(end) is not int or not 0 < start < 1000 or end != start + 1):
            raise ValueError("malformed camp levels")
        # Old posts have no separate pet name. Only take a short game label
        # from the exact native format when both levels match the evidence.
        suffix = f"从 Lv.{start} 升至 Lv.{end}，出发时可能已有经验"
        target = event.get("target")
        pet = bbs_game_label(target[:-len(suffix)], "宠物") if isinstance(target, str) and target.endswith(suffix) else "宠物"
        title = bbs_game_label(event.get("floorName"), "野外") + " · 练宠见闻"
        facts = [f"单人练宠，{pet}从 Lv.{start} 升至 Lv.{end}。"]
        summary = "出发前可能已积累经验，本次升级无法推算练级速度。"
        status = "历史记录" if stale else "单次实测"
    elif kind == "quest_help_v1":
        if post.get("board") != "help" or "camp" in event or not isinstance(event.get("questHelp"), dict):
            raise ValueError("malformed quest request")
        q = bbs_tagged_fields(event["questHelp"], ("quest", "reason", "need", "item", "proof", "witnessLevel", "resolved"))
        quest, reason, need = q.get("quest"), q.get("reason"), q.get("need")
        if (not isinstance(quest, str) or not re.fullmatch("[a-z0-9-]{1,64}", quest)
                or type(need) is not int or not 1 <= need <= 45 or reason not in ("bag", "pet", "feather", "item")
                or type(event.get("until")) is not int or not created < event["until"] <= created + BBS_FRESH
                or type(q.get("resolved", False)) is not bool):
            raise ValueError("malformed quest conditions")
        stale = now >= event["until"]
        titles = bbs_quest_titles(REPO / "server/internal/activities/flows.json")
        title = titles.get(quest, "任务") + " · 卡关求助"
        item = bbs_game_label(q.get("item"), "指定道具" if reason == "item" else "目的地")
        requirement = {"bag": f"背包留出 {need} 格", "pet": f"随身宠物栏留出 {need} 格",
                       "item": f"备好{item} ×{need}", "feather": f"备好飞往{item}的羽毛 ×{need}"}[reason]
        facts = [f"卡在这一步，需要{requirement}。"]
        level = q.get("witnessLevel")
        witnessed = type(level) is int and 0 < level < 1000 and q.get("proof") == ("flight" if reason == "feather" else "pass")
        summary = ""
        if witnessed:
            result = f"用羽毛飞往{item}并成功落地" if reason == "feather" else "满足条件后已通过同一步"
            summary = f"Lv.{level} 居民独立实测，{result}。"
        if q.get("resolved"):
            status = "求助者已完成任务"
        elif stale:
            status = "求助已过期"
        else:
            status = "已有实测回复" if witnessed else "等待实测"
    else:
        raise ValueError("unrecognized observation")
    return {"id": bbs_int(post.get("id")), "line": bbs_int(post.get("line")), "author": "匿名居民",
            "created": created, "title": title, "facts": facts, "summary": summary,
            "experienceStatus": status, "stale": stale, "event": True, "adopted": 0, "adoptions": [],
            "results": {"good": 0, "poor": 0, "fail": 0}, "support": 0, "oppose": 0, "points": 0, "score": ""}


def bbs_view(post, now):
    training, event = post.get("training"), bbs_event_fields(post.get("event"))
    if isinstance(event, dict) and ("camp" in event or "questHelp" in event
                                    or event.get("kind") in ("mountPractice", "quest_help_v1")):
        return bbs_observation(post, event, now)
    if isinstance(event, dict) and (event.get("kind") == "quest_fare_v1" or "fare" in event):
        fare, title, created = event.get("fare"), event.get("target"), post.get("created")
        if (post.get("board") != "chat" or post.get("v") != 1 or event.get("kind") != "quest_fare_v1"
                or training is not None or post.get("experience") is not None or event.get("camp") is not None
                or not isinstance(fare, dict) or not isinstance(title, str) or not title.strip()
                or not isinstance(fare.get("quest"), str) or not fare["quest"]
                or not isinstance(fare.get("revision"), str) or not re.fullmatch("[0-9a-f]{64}", fare["revision"])
                or type(created) is not int or not 0 < created <= now):
            raise ValueError("malformed fare report")
        stale = now - created >= BBS_FRESH
        return {"id": bbs_int(post.get("id")), "line": bbs_int(post.get("line")), "author": "匿名居民",
                "created": created, "title": f"{title} · 筹足路费后完成任务",
                "facts": ["一名居民通过采猎补给流程筹足路费，接回并完成了原任务。"],
                "summary": "出发前先核对已有羽毛和差额，留足治疗费与补给钱。可先卖多余物品，再决定是否需要打猎。",
                "experienceStatus": "历史记录" if stale else "单次实测", "stale": stale, "event": True,
                "adopted": 0, "results": {"good": 0, "poor": 0, "fail": 0}, "adoptions": [],
                "support": 0, "oppose": 0, "points": 0, "score": ""}
    # Supply requests must never fall through to training or stall rendering.
    if isinstance(event, dict) and event.get("kind") == "supplies":
        if post.get("board") != "help" or training is not None or not isinstance(event.get("floorName", ""), str):
            raise ValueError("malformed supply request")
        # postResidentBBSEvent publishes supply requests without scoring.
        # Settlement updates the receipt, never votes or training outcomes.
        post = dict(post, adopted=0, succeeded=0, poor=0, failed=0, adoptions=[],
                    scored=False, support=0, oppose=0, points=0)
    if post.get("board") == "experience":
        return bbs_experience_post(post, now)
    # A misfiled anonymous guide must never expose names or count as training.
    if post.get("experience") is not None:
        raise ValueError("experience payload on unrelated board")
    adopted = bbs_int(post.get("adopted"))
    counts = {key: bbs_int(post.get(field)) for key, field in
              (("good", "succeeded"), ("poor", "poor"), ("fail", "failed"))}
    if adopted:
        summary = f"{adopted} 位居民照着试过：相符 {counts['good']}，偏低 {counts['poor']}，失败 {counts['fail']}"
    else:
        summary = "还没有居民照着去试"
    rows = post.get("adoptions")
    rows = [row for row in rows if isinstance(row, dict)] if isinstance(rows, list) else []
    support, oppose = bbs_int(post.get("support")), bbs_int(post.get("oppose"))
    if post.get("scored") is True:
        score = f"支持 {support}，反对 {oppose}，本帖 {bbs_number(post.get('points'))} 分"
    else:
        score = f"支持 {support}，反对 {oppose}，本帖不计分"
    view = {"id": bbs_int(post.get("id")), "line": bbs_int(post.get("line")),
            "author": str(post.get("authorName") or "某居民"), "created": bbs_int(post.get("created")),
            "title": "居民帖子", "facts": [], "stale": False, "event": False, "adopted": adopted, "results": counts,
            "summary": summary, "support": support, "oppose": oppose,
            "points": bbs_int(post.get("points")) if post.get("scored") is True else 0, "score": score,
            "adoptions": [bbs_adoption(row) for row in sorted(rows, key=lambda row: bbs_int(row.get("at")),
                                                              reverse=True)[:5]]}
    if isinstance(training, dict):
        view.update(bbs_training_post(post, training, now))
        if view["checked"] and not adopted:
            view["summary"] = "已有顺路复验，暂无居民专程照帖尝试。"
    elif isinstance(event, dict):
        view.update(bbs_event_post(post, event, now))
    return view


class BBSObject(dict):
    # A plain dict loses the last assignment order in ID, id, ID.
    # Keep nested objects usable as ordinary maps by the existing views.
    def __init__(self, pairs):
        super().__init__(pairs)
        self.pairs = pairs


def bbs_post_fields(raw):
    # Go's encoding/json matches ResidentBBSPost tags case-insensitively.
    # Fold only the envelope fields used to identify and vet guides. Do not
    # rewrite nested maps such as reader IDs. Repeated fields are ambiguous:
    # reserve the ID for conflict detection but never render the row.
    fields = {"line", "id", "seq", "board", "created", "experience", "training", "event", "succeeded", "failed"}
    post = {}
    ambiguous = False
    for name, value in raw.pairs:
        folded = name.casefold()
        if folded in fields:
            name = folded
            if name in post:
                ambiguous = True
                if value is None and name in ("line", "id"):
                    continue  # JSON null leaves Go scalar fields unchanged.
        post[name] = value
    return post, ambiguous


def resident_forum(path, now=None):
    """Read resident forum posts from the game database without writing."""
    now = int(now if now is not None else time.time())
    posts = {board: [] for board, _, _ in BBS_BOARDS}
    available = path.is_file()
    if available:
        try:
            with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True, timeout=0.25)) as db:
                rows = db.execute("SELECT key, value FROM kv WHERE key GLOB 'bbs:post:*'").fetchall()
        except sqlite3.Error:
            rows, available = [], False
        guides = {}
        live_guides = {}
        identities = {}
        for storage_key, raw in rows:
            try:
                post = json.loads(raw, object_pairs_hook=BBSObject)
                if not isinstance(post, BBSObject):
                    continue
                post, ambiguous = bbs_post_fields(post)
                board = post.get("board")
                line, post_id = post.get("line"), post.get("id")
                # EnableResidentBBS reserves IDs across all boards on a line,
                # even for posts the dashboard cannot render.
                valid_id = (type(post_id) is int and 0 < post_id < 1 << 63 and
                            type(line) is int and -(1 << 63) <= line < 1 << 63 and
                            storage_key.startswith(f"bbs:post:{line}:"))
                seq = post.get("seq", 0)
                valid_seq = type(seq) is int and 0 <= seq < 1 << 63
                live_slot = (valid_id and valid_seq and isinstance(board, str) and
                             storage_key == f"bbs:post:{line}:{board}:{seq % BBS_RING:03}")
                if valid_id:
                    identity = (line, post_id)
                    identities[identity] = identities.get(identity, 0) + 1
                    if ambiguous or board != "experience":
                        guides[identity] = None
                    else:
                        if not valid_seq or post.get("training") is not None or post.get("event") is not None:
                            guides[identity] = None
                            continue
                        # Check raw pairs before serialization collapses repeated
                        # keys, including on copies outside the live slot.
                        try:
                            post["experience"] = bbs_guide_fields(post.get("experience"))
                        except ValueError:
                            guides[identity] = None
                            continue
                        # Keep conflicts excluded regardless of row order. An
                        # identical copy alone cannot replace a retired slot.
                        payload = json.dumps(post, sort_keys=True)
                        if guides.setdefault(identity, payload) != payload:
                            guides[identity] = None
                        if live_slot:
                            live_guides[identity] = bbs_view(post, now)
                if not ambiguous and board != "experience" and board in posts and bbs_int(post_id) > 0:
                    view = bbs_view(post, now)
                    # Only the original slot receives settlement updates.
                    if ("aidStatus" in view or "experienceStatus" in view or "stall" in view) and not live_slot:
                        continue
                    posts[board].append(view)
            except Exception:  # noqa: BLE001 - any malformed post is skipped, not fatal
                continue
        for board in ("chat", "help", "trade"):
            posts[board] = [v for v in posts[board] if ("experienceStatus" not in v and "stall" not in v)
                            or identities.get((v["line"], v["id"])) == 1]
        posts["experience"].extend(view for identity, view in live_guides.items()
                                   if guides[identity] is not None)
    boards, totals = [], {"posts": 0, "adopted": 0, "good": 0, "poor": 0, "fail": 0}
    supply = {"consumed": 0, "unchanged": 0}
    for board, name, note in BBS_BOARDS:
        views = sorted(posts[board], key=lambda view: (view["created"], view["id"]), reverse=True)
        totals["posts"] += len(views)
        for view in views:
            if board == "experience":
                for key in supply:
                    supply[key] += view["supplyRecords"][key]
            if board != "train":
                continue
            totals["adopted"] += view["adopted"]
            for key in ("good", "poor", "fail"):
                totals[key] += view["results"][key]
        # Show active stalls before recent history, including when the ring is full.
        if board == "trade":
            views.sort(key=lambda view: view.get("stall", {}).get("state") != "open")
        entry = {"id": board, "name": name, "note": note, "count": len(views), "posts": views[:BBS_PAGE]}
        if board == "train":
            entry["checked"] = sum(view.get("checked", 0) for view in views)
        boards.append(entry)
    return {"updated": now, "available": available, "boards": boards, "totals": totals, "supplyRecords": supply}


# Behavior-point spend funnel (#608). Only these fixed keys are summed across
# lines; anything else in the status is ignored, so no free text reaches the page.
SPEND_BLOCK_KEYS = ("pets_full", "bag_full", "budget", "cooldown", "life_cap", "taken", "unusable", "other", "none")
SPEND_FUNNEL_GROUPS = {
    "considered": ("total", "no_pet", "weak_pet", "stall", "surplus", "rank_risk"),
    "considered_by_life": ("life_1", "life_2", "life_3_10", "life_11_plus"),
    "model_none": ("rank_risk", "not_needed", "save", "no_fit", "other"),
    "exchanged_by_life": ("life_1", "life_2", "life_3_10", "life_11_plus"),
    # #531: what stopped the nearest pet / item offer when nothing was open.
    "no_candidates_pet": SPEND_BLOCK_KEYS,
    "no_candidates_item": SPEND_BLOCK_KEYS,
}
SPEND_FUNNEL_COUNTS = ("no_candidates", "asked_model", "reserved_calls", "model_busy", "model_chose",
                       "model_invalid", "fallback", "fallback_none", "commit_blocked", "exchanged",
                       "room_queued", "room_stored", "room_dropped", "floor_raised", "floor_exchanged")


def funnel_count(value):
    return value if isinstance(value, int) and not isinstance(value, bool) and value >= 0 else 0


def spend_funnel(lines):
    """Sums the per-line spend funnels; None when no line reports one."""
    reported = [line["spend_funnel"] for line in lines if isinstance(line.get("spend_funnel"), dict)]
    if not reported:
        return None
    total = {key: sum(funnel_count(f.get(key)) for f in reported) for key in SPEND_FUNNEL_COUNTS}
    for group, keys in SPEND_FUNNEL_GROUPS.items():
        parts = [f.get(group) if isinstance(f.get(group), dict) else {} for f in reported]
        total[group] = {key: sum(funnel_count(part.get(key)) for part in parts) for key in keys}
    return total


WORK_BLOCK_REASONS = ("no_spot", "pet_weak", "gold", "item", "quest_location", "route")


PLANNER_COUNTS = ("calls", "dispatched", "changed", "completed")
SCRIPT_OUTCOMES = ("useful", "no_progress", "before_attempt", "supply_pause", "defeat", "blocked", "interrupted")


def planner_totals(reported, line_count):
    # Only aggregate a complete set of known counters for each reporting line.
    def valid(row, fields):
        return isinstance(row, dict) and all(type(row.get(k)) is int and row[k] >= 0 for k in fields)

    models = [s["model"] for s in reported if valid(s.get("model"), PLANNER_COUNTS)]
    if not models:
        return None
    total = {k: sum(m[k] for m in models) for k in PLANNER_COUNTS}
    # Each event bit can be set once per call. Budget denials precede calls.
    events = ("life", "changed", "completed", "blocked", "reviews")
    fields = events + ("calls", "budget")
    triggers = [m for m in models if valid(m, fields)
                and all(m[k] <= m["calls"] for k in events + ("dispatched",))
                and sum(m[k] for k in events) >= m["calls"]]
    total["triggers"] = dict(lines=len(triggers), **{
        k: sum(m[k] for m in triggers) for k in fields
    }) if triggers else None
    # A prioritized wish may dispatch, fail to dispatch, or have no bid.
    # Unanswered calls need not have an outcome yet.
    skipped = ("kept", "invalid", "timeout", "stale")
    fields = skipped + ("calls", "wishes", "dispatched", "dispatch_failed")
    decisions = [m for m in models if valid(m, fields)
                 and sum(m[k] for k in skipped) + max(m["wishes"], m["dispatched"] + m["dispatch_failed"]) <= m["calls"]]
    total["decisions"] = dict(lines=len(decisions), **{
        k: sum(m[k] for m in decisions) for k in fields
    }) if decisions else None
    # Each callback has one elapsed bucket. The 8s request deadline and
    # discard flags can overlap, but neither can lead to a dispatch.
    buckets = ("under_2s", "from_2_to_under_5s", "from_5s")
    fields = buckets + ("request_deadline", "discarded")
    callbacks = []
    for m in models:
        timing = m.get("callbacks")
        if not valid(timing, fields):
            continue
        received = sum(timing[k] for k in buckets)
        if (timing["request_deadline"] <= timing["from_5s"]
                and m["dispatched"] + max(timing["request_deadline"], timing["discarded"]) <= received <= m["calls"]):
            callbacks.append(m)
    total["callbacks"] = None
    if callbacks:
        counts = {k: sum(m["callbacks"][k] for m in callbacks) for k in fields}
        total["callbacks"] = dict(lines=len(callbacks), calls=sum(m["calls"] for m in callbacks),
                                  dispatched=sum(m["dispatched"] for m in callbacks),
                                  received=sum(counts[k] for k in buckets), **counts)
    # The world counts one reason per timeout, giving request deadlines
    # precedence. An omitted all-zero breakdown also occurs on older builds.
    phases = ("request", "before_callback", "after_callback")
    timeouts = []
    for m in models:
        reasons = m.get("timeout_reasons")
        if (valid(m, ("timeout",)) and valid(reasons, phases)
                and sum(reasons[k] for k in phases) == m["timeout"]
                and m["timeout"] + m["dispatched"] <= m["calls"]):
            timeouts.append(reasons)
    total["timeout_reasons"] = None
    if timeouts:
        counts = {k: sum(row[k] for row in timeouts) for k in phases}
        total["timeout_reasons"] = dict(lines=len(timeouts), timeout=sum(counts.values()), **counts)
    outcomes = [m["script_outcomes"] for m in models if valid(m.get("script_outcomes"), SCRIPT_OUTCOMES)]
    # Go omits all-zero evidence groups. Older builds also omit them.
    flights = [m for m in models if valid(m, ("flights_paid", "flights_advanced"))
               and m["flights_advanced"] <= m["flights_paid"]]
    stage_keys = ("requests", "replies", "dispatched", "paid", "advanced")

    def payments_fit(m, paid, advanced):
        return (advanced <= paid <= m["flights_paid"]
                and 0 <= m["flights_advanced"] - advanced <= m["flights_paid"] - paid)

    def stages_fit(m, *groups):
        # A request can carry several offers, but only one reply can be
        # selected. The remaining orders must fit the remaining dispatches.
        replies = sum(g["replies"] for g in groups)
        dispatched = sum(g["dispatched"] for g in groups)
        paid = sum(g["paid"] for g in groups)
        advanced = sum(g["advanced"] for g in groups)
        return (payments_fit(m, paid, advanced)
                and all(g["paid"] <= g["dispatched"] <= g["replies"] <= g["requests"] <= m["calls"]
                        for g in groups)
                and m["flights_paid"] - paid <= m["dispatched"] - dispatched <= m["calls"] - replies)

    forum, forum_stages, personal_stages = [], [], []
    other_paid = other_advanced = 0
    for m in flights:
        f, p = m.get("forum_flights"), m.get("personal_flights")
        # Older forum receipts start at payment. Preserve that coverage
        # separately, without inferring personal evidence from the difference.
        receipt = (valid(f, ("paid", "advanced", "promoted")) and f["promoted"] <= f["advanced"]
                   and payments_fit(m, f["paid"], f["advanced"]))
        if receipt:
            forum.append(f)
            other_paid += m["flights_paid"] - f["paid"]
            other_advanced += m["flights_advanced"] - f["advanced"]
        has_forum = receipt and valid(f, stage_keys) and stages_fit(m, f)
        has_personal = valid(p, stage_keys) and stages_fit(m, p)
        if has_personal and receipt:
            if has_forum:
                if not stages_fit(m, f, p):
                    continue  # Conflicting sources cannot establish either decision chain.
            elif not payments_fit(m, f["paid"] + p["paid"], f["advanced"] + p["advanced"]):
                continue
        if has_forum:
            forum_stages.append(f)
        if has_personal:
            personal_stages.append(p)
    for key, rows in (("forum_flight_stages", forum_stages), ("personal_flight_stages", personal_stages)):
        total[key] = dict(lines=len(rows), **{
            k: sum(row[k] for row in rows) for k in stage_keys
        }) if rows else None
    total["other_flights"] = dict(lines=len(forum), paid=other_paid, advanced=other_advanced) if forum else None
    total["flights"] = dict(lines=len(flights), paid=sum(m["flights_paid"] for m in flights),
                            advanced=sum(m["flights_advanced"] for m in flights)) if flights else None
    total["forum_flights"] = dict(lines=len(forum), **{
        k: sum(f[k] for f in forum) for k in ("paid", "advanced", "promoted")
    }) if forum else None
    # Each preparation consumes one offer and can credit at most one milestone.
    keys = ("offers", "preparations", "route_starts", "pet_levels")
    fields = tuple("training_" + k for k in keys)
    training = [m for m in models if valid(m, fields)
                and m["training_route_starts"] + m["training_pet_levels"] <= m["training_preparations"]
                <= m["training_offers"] <= m["calls"]
                and m["training_preparations"] <= m["dispatched"]]
    total["training"] = dict(lines=len(training), **{
        k: sum(m["training_" + k] for m in training) for k in keys
    }) if training else None
    # Each training offer has at most one remedy. Validate both the
    # evidence-backed subset and the remainder on the same process.
    stages = ("offers", "replies", "dispatched", "progressed")
    actions = ("sale", "practice")
    forum_training = []
    for m in training:
        group = m.get("forum_training")
        if not isinstance(group, dict) or not all(valid(group.get(a), stages) for a in actions):
            continue
        sale, practice = group["sale"], group["practice"]
        if any(g["progressed"] > g["dispatched"] or g["dispatched"] > g["replies"]
               or g["replies"] > g["offers"] for g in (sale, practice)):
            continue
        routes = m["training_route_starts"] - sale["progressed"]
        levels = m["training_pet_levels"] - practice["progressed"]
        prepared = m["training_preparations"] - sale["dispatched"] - practice["dispatched"]
        offered = m["training_offers"] - sale["offers"] - practice["offers"]
        if min(routes, levels) >= 0 and routes + levels <= prepared <= offered:
            forum_training.append(group)
    total["forum_training"] = dict(lines=len(forum_training), **{
        a: {k: sum(g[a][k] for g in forum_training) for k in stages} for a in actions
    }) if forum_training else None
    # A purchase callback can precede a timeout of the same trip.
    # Only failed trips and actual withdrawals are disjoint dispatches.
    fields = ("supplies_bought", "supplies_withdrawn", "supply_failed", "supply_gold")
    supplies = [m for m in models if valid(m, fields)
                and m["supplies_withdrawn"] + m["supply_failed"] <= m["dispatched"]
                and (m["dispatched"] or not m["supplies_bought"])
                and (m["supplies_bought"] or not m["supply_gold"])]
    total["supply"] = dict(lines=len(supplies),
                           bought=sum(m["supplies_bought"] for m in supplies),
                           withdrawn=sum(m["supplies_withdrawn"] for m in supplies),
                           failed=sum(m["supply_failed"] for m in supplies),
                           gold=sum(m["supply_gold"] for m in supplies)) if supplies else None
    # One request can carry both the last personal shortfall and a peer completion.
    # Validate each group independently against the same line's planner totals.
    def fare_totals(key):
        fields = ("requests", "forage_replies", "trips", "funded", "resumed", "completed")
        fares = []
        for m in models:
            fare = m.get(key)
            if not valid(fare, fields):
                continue
            trips, funded, resumed = (m.get("forage_" + k, 0) for k in ("trips", "funded", "resumed"))
            # Expiry was added later. Where reported it excludes funding on the same trip.
            expired = m.get("forage_expired_short", 0)
            group_expired = fare.get("expired_short", 0)
            if not all(type(n) is int for n in (trips, funded, resumed, expired, group_expired)):
                continue
            if (fare["completed"] <= fare["resumed"] <= fare["funded"] <= fare["trips"]
                    <= fare["forage_replies"] <= fare["requests"] <= m["calls"]
                    and fare["resumed"] <= resumed <= funded <= trips <= m["dispatched"] <= m["calls"]
                    and 0 <= group_expired <= expired and fare["funded"] + group_expired <= fare["trips"]
                    and fare["funded"] <= funded
                    and funded - fare["funded"] + expired - group_expired <= trips - fare["trips"]
                    <= m["calls"] - fare["forage_replies"]):
                fares.append(fare)
        if not fares:
            return None
        result = dict(lines=len(fares), **{k: sum(f[k] for f in fares) for k in fields})
        # Own-gap reporting always includes expiry, omitting zero. Older peer reports predate it.
        if key == "own_fare_gap":
            result["expired_short"] = sum(f.get("expired_short", 0) for f in fares)
        return result

    total["peer_fare"] = fare_totals("peer_fare")
    total["own_fare_gap"] = fare_totals("own_fare_gap")
    # The planner records exactly one reason per stale call. Only a reply
    # can reach option revalidation, so these reasons must be zero before it.
    state = ("event", "floor", "life", "goal", "intent_until", "busy")
    options = ("wish", "action", "supply_need", "supply_quote", "training_quote")
    reasons = dict.fromkeys(("lines", "before", "after") + options, 0)
    reasons["before_state"] = dict.fromkeys(state, 0)
    reasons["after_state"] = dict.fromkeys(state, 0)
    floors, rechecks = [], []
    for m in models:
        before, after = m.get("stale_before_callback"), m.get("stale_after_callback")
        if not (valid(m, ("stale",)) and valid(before, ("floor",)) and valid(after, ("floor",))):
            continue
        moved = before["floor"] + after["floor"]
        if not moved <= m["stale"] <= m["calls"] - m["dispatched"]:
            continue
        if (valid(before, state + options) and valid(after, state + options)
                and not any(before[k] for k in options)):
            pre = sum(before[k] for k in state)
            post = sum(after[k] for k in state + options)
            if pre + post == m["stale"]:
                reasons["lines"] += 1
                reasons["before"] += pre
                reasons["after"] += post
                for k in state:
                    reasons["before_state"][k] += before[k]
                    reasons["after_state"][k] += after[k]
                for k in options:
                    reasons[k] += after[k]
        floors.append((before["floor"], after["floor"]))
        # Both counters use omitempty. Only a reported queue establishes
        # support on this line and lets us interpret omitted sends as zero.
        queued, sent = m.get("floor_rechecks_queued"), m.get("floor_rechecks_sent", 0)
        if type(queued) is int and type(sent) is int and 0 <= sent <= queued <= moved:
            rechecks.append((queued, sent))
    total["stale_reasons"] = reasons if reasons["lines"] else None
    total["floor_stale"] = dict(lines=len(floors), before=sum(b for b, _ in floors),
                                after=sum(a for _, a in floors)) if floors else None
    total["floor_rechecks"] = dict(lines=len(rechecks), queued=sum(q for q, _ in rechecks),
                                   sent=sum(s for _, s in rechecks)) if rechecks else None
    total["lines"] = line_count
    total["model_lines"] = len(models)
    total["outcome_lines"] = len(outcomes)
    total["outcomes"] = {k: sum(o[k] for o in outcomes) for k in SCRIPT_OUTCOMES} if outcomes else None
    return total


RESUME_MISSES = ("blocked", "deadline", "activity_changed", "interrupted",
                 "superseded", "closed", "queue_full", "life_ended")


def resume_totals(reported, line_count):
    """Count attempts in each line's current process, including inherited attempts."""
    fields = ("resume_inherited", "resume_queued", "resume_pending", "resume_applied", "resumed", "resume_failed")
    rows = []
    for row in reported:
        if not all(type(row.get(k)) is int and row[k] >= 0 for k in fields):
            continue
        # An intent can be applied repeatedly for the same attempt.
        attempts = row["resume_inherited"] + row["resume_queued"]
        if attempts == row["resumed"] + row["resume_failed"] + row["resume_pending"]:
            rows.append(row)
    if not rows:
        return None
    total = {k: sum(row[k] for row in rows) for k in fields}
    # Only reconcile reasons within a process. Older lines still contribute
    # to the attempt totals even if they do not report a breakdown.
    details = []
    for row in rows:
        misses = row.get("resume_misses")
        if (isinstance(misses, dict)
                and all(type(misses.get(k)) is int and misses[k] >= 0 for k in RESUME_MISSES)
                and sum(misses[k] for k in RESUME_MISSES) == row["resume_failed"]):
            details.append(misses)
    if details:
        reasons = {k: sum(d[k] for d in details) for k in RESUME_MISSES}
        total["misses"] = dict(lines=len(details), count=sum(reasons.values()), reasons=reasons)
    return dict(total, lines=len(rows), total_lines=line_count, decided=total["resumed"] + total["resume_failed"])


def work_blocks(lines):
    """Sums the residents' blocked-goal counters (#615); None when no line keeps a ledger."""
    reported = [line["work_ledger"] for line in lines if isinstance(line.get("work_ledger"), dict)]
    if not reported:
        return None
    total = {"blocks": sum(funnel_count(s.get("blocks")) for s in reported)}
    # Releases and switches can concern blocks inherited from a previous
    # process. New blocks are not a denominator for these events.
    for group, fields in (("release_lines", ("block_releases", "blocked_seconds")),
                          ("switch_lines", ("switched_after_block",)),
                          ("filler_lines", ("fillers", "fillers_closed"))):
        rows = [row for row in reported if all(type(row.get(k)) is int and row[k] >= 0 for k in fields)]
        if group == "release_lines":
            rows = [row for row in rows if row["block_releases"] or not row["blocked_seconds"]]
        total[group] = len(rows)
        for key in fields:
            total[key] = sum(row[key] for row in rows) if rows else None

    # Every booking increments blocks and one reason together. Check each
    # process separately so opposite errors on two lines cannot cancel.
    parts = []
    block_lines = 0
    for row in reported:
        blocks = row.get("blocks")
        if type(blocks) is not int or blocks < 0:
            continue
        block_lines += 1
        part = row.get("blocked_by_reason")
        if (isinstance(part, dict)
                and all(type(part.get(k)) is int and part[k] >= 0 for k in WORK_BLOCK_REASONS)
                and sum(part[k] for k in WORK_BLOCK_REASONS) == blocks):
            parts.append(part)
    total.update(total_lines=len(lines), block_lines=block_lines, reason_lines=len(parts))
    total["by_reason"] = {k: sum(part[k] for part in parts) for k in WORK_BLOCK_REASONS} if parts else None
    total["mode"] = "/".join(sorted({str(s.get("mode", "")) for s in reported}))
    total["resume"] = resume_totals(reported, len(lines))
    total["planner"] = planner_totals(reported, len(lines))
    total["average_blocked_minutes"] = (round(total["blocked_seconds"] / 60 / total["block_releases"], 1)
                                        if total["block_releases"] else None)
    return total


# Approved monthly model budget for the whole project (#608), in US dollars.
MODEL_MONTHLY_ALERT_USD = 40.0


def model_usage_total(lines):
    """Cross-line model cost: the $40 budget applies to the project total."""
    usages = [line.get("model_usage") or {} for line in lines]
    cost = sum(u.get("cost_today_usd", 0) for u in usages)
    month = sum(u.get("projected_month_usd", 0) for u in usages)
    return {
        "cost_today_usd": cost,
        "projected_month_usd": month,
        "usage_spike": month > MODEL_MONTHLY_ALERT_USD or any(u.get("usage_spike") for u in usages),
    }


def resident_snapshot(saved, live):
    actor = {**saved, **live, "aiMount": live["Mount"]}
    # A live exchange can precede its save. Keep the same cut for the
    # balance, spending, tier counts and receipts shown in the book.
    if "TotalPoints" in saved:
        actor["BehaviorSpent"] = saved["BehaviorSpent"]
        actor["BehaviorExchanges"] = saved["BehaviorExchanges"]
    elif live.get("BehaviorScore") is not None:
        score = live["BehaviorScore"]
        actor["TotalPoints"] = score["balance"]
        actor["ScoreBook"] = score
        actor["BehaviorSource"] = "live"
        actor.setdefault("BehaviorExchanges", {})
    return actor


PHASE_KEYS = ("battle", "waiting", "trading", "supply", "dialogue", "route", "script", "unknown")


def activity_phases(lines):
    """Return complete, fixed-key counts only. Older snapshots have no phases."""
    if not lines:
        return None
    totals = {group: dict.fromkeys(PHASE_KEYS, 0) for group in ("humans", "residents")}
    for line in lines:
        phases = line.get("activity_phases")
        if not isinstance(phases, dict):
            return None
        for group, population in (("humans", line.get("humans")), ("residents", len(line["residents"] or []))):
            counts = phases.get(group)
            if not isinstance(counts, dict) or type(population) is not int:
                return None
            for key in PHASE_KEYS:
                n = counts.get(key)
                if type(n) is not int or n < 0:
                    return None
                totals[group][key] += n
            if sum(counts[key] for key in PHASE_KEYS) != population:
                return None
    return totals


def game_world(path):
    game = dict(game_saves(path))
    game["financial_interactions"] = resident_financial_interactions(path, game["residents"])
    game["behavior_score_version"] = 1
    game["unified"] = path.with_name("unified-world").is_file()
    if not game["unified"]:
        return game
    live = read_json(path.with_name("resident-world.json"), {})
    if not 0 <= time.time() - live.get("updated", 0) < 10:
        return game
    profiles = {actor["Profile"]: actor for actor in game["residents"]}
    game["live"] = {"updated": live["updated"], "lines": [
        {**{k: v for k, v in line.items() if k not in ("residents", "spend_funnel", "work_ledger", "activity_phases")},
         "resident_count": len(line["residents"] or [])}
        for line in live["lines"]
    ], "activity_phases": activity_phases(live["lines"]),
        "spend_funnel": spend_funnel(live["lines"]), "work_blocks": work_blocks(live["lines"]),
        "model_usage_total": model_usage_total(live["lines"])}
    game["residents"] = [
        resident_snapshot(profiles.get(actor["Profile"], {}), actor)
        for line in live["lines"] for actor in (line["residents"] or [])
    ]
    return game


def snapshot(campaign=None):
    campaigns = campaign_list()
    selected = next((s for s in campaigns if s["id"] == campaign), campaigns[0] if campaigns else None)
    series, residents, histories, live_round = [], [], {}, None
    if selected:
        root = SIM / "campaigns" / selected["id"]
        series, residents, histories = checkpoints(root)
        if selected["status"] == "running":
            live = read_json(root / "live.json", {})
            if live.get("round", 0) > selected.get("completed_rounds", 0):
                residents, live_round = live.get("residents", []), live["round"]
    recent = recent_tests()
    tasks = {}
    for kind in ("simulation", "tests", "review"):
        state = read_json(SIM / "tasks" / f"{kind}.json")
        if state and state.get("status") == "running" and not lock_held(SIM / "tasks" / f"{kind}.lock"):
            state["status"] = "interrupted"
        tasks[kind] = state
    training = tasks["simulation"] or {}
    tracked = set(training.get("campaigns", []))
    try:
        review = (SIM / "reviews" / "latest.md").read_text()[:8000]
    except OSError:
        review = ""
    return {
        "updated": int(time.time()), "campaigns": campaigns, "selected": selected,
        "training": {"target": training.get("target_rounds"),
                     "completed": sum(s.get("completed_rounds", 0) for s in campaigns if s["id"] in tracked),
                     "active_lanes": len(training.get("active_lanes", [])) if training.get("status") == "running" else 0,
                     "resources": read_resources(REPO)},
        "review": review,
        "series": series, "residents": residents, "histories": histories, "live_round": live_round,
        "tests": recent, "development": development_log(),
        "game": game_world(REPO / ".local" / "saserver-ai.db"),
        "tasks": tasks,
        "decisions": read_json(HERE / "decisions.json", []),
        "rules": source_rules(),
    }


def accepts_gzip(header):
    """Whether an Accept-Encoding header allows gzip (RFC 9110 §12.5.3).

    An explicit gzip entry decides by its q value; otherwise a "*" entry does.
    q=0 means "not acceptable".
    """
    explicit = wildcard = None
    for part in header.split(","):
        name, _, params = part.strip().partition(";")
        name = name.strip().lower()
        if not name:
            continue
        q = 1.0
        for param in params.split(";"):
            key, _, value = param.strip().partition("=")
            if key.strip().lower() == "q":
                try:
                    q = float(value.strip())
                except ValueError:
                    q = 0.0
        if name in ("gzip", "x-gzip"):
            explicit = q if explicit is None else max(explicit, q)
        elif name == "*":
            wildcard = q
    if explicit is not None:
        return explicit > 0
    return wildcard is not None and wildcard > 0


class Handler(BaseHTTPRequestHandler):
    SERVER_NAME = "Stoneage dashboard"
    PREFIX = "/8802"
    STATIC = {"/": ("index.html", "text/html"), "/app.js": ("app.js", "text/javascript"),
              "/style.css": ("style.css", "text/css"),
              "/resident-story.js": ("resident-story.js", "text/javascript"),
              "/work.js": ("work.js", "text/javascript"),
              "/bbs.js": ("bbs.js", "text/javascript")}

    # Keep expensive reads away from the release, work and snapshot routes.
    # Independent slots allow a wallet or a story while a download is slow.
    _history_slots = {name: threading.BoundedSemaphore(1) for name in ("money", "story", "file")}

    def end_response(self, length):
        self.send_header("Content-Length", str(length))
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("Referrer-Policy", "no-referrer")
        self.send_header("Content-Security-Policy",
                         "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
        self.end_headers()

    def send_history(self, path, profile, send_body):
        sent = False
        try:
            with history_download(path, profile) as download:
                if download is None:
                    self.send_error(404)
                    return
                length, chunks = download
                attachment = profile.replace(":", "-") + ".json"
                self.send_response(200)
                self.send_header("Content-Type", "application/json; charset=utf-8")
                self.send_header("Content-Disposition", f'attachment; filename="{attachment}"')
                self.send_header("Cache-Control", "no-store")
                sent = True
                self.end_response(length)
                if send_body:
                    if hasattr(self, "connection"):
                        self.connection.settimeout(15)
                    for chunk in chunks:
                        self.wfile.write(chunk)
        except (OSError, ValueError, sqlite3.Error):
            self.close_connection = True
            if not sent:
                self.send_error(503)

    def respond(self, send_body):
        url = urlsplit(self.path)
        if url.path == self.PREFIX:
            self.send_response(308)
            self.send_header("Location", self.PREFIX + "/" + ("?" + url.query if url.query else ""))
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        path = url.path
        if path.startswith(self.PREFIX + "/"):
            path = path.removeprefix(self.PREFIX)
        if path == "/api/snapshot":
            campaign = parse_qs(url.query).get("campaign", [None])[0]
            if campaign is not None and not NAME.fullmatch(campaign):
                self.send_error(400)
                return
            data = json.dumps(snapshot(campaign), ensure_ascii=False).encode()
            mime = "application/json"
        elif path == "/api/work":
            board = work_board()
            data = json.dumps(board, ensure_ascii=False).encode()
            mime = "application/json"
        elif path == "/api/bbs":
            data = json.dumps(resident_forum(REPO / ".local" / "saserver-ai.db"), ensure_ascii=False).encode()
            mime = "application/json"
        elif path == "/api/resident-history":
            args = parse_qs(url.query)
            profile = args.get("profile", [""])[0]
            view = args.get("view", [""])[0]
            money = view == "money"
            if not RESIDENT_PROFILE.fullmatch(profile):
                self.send_error(400)
                return
            source = REPO / ".local" / "saserver-ai.db"
            slot = self._history_slots.get(view, self._history_slots["file"])
            if not slot.acquire(blocking=False):
                self.send_error(503, "Resident history busy")
                return
            try:
                if view not in ("money", "story"):
                    return self.send_history(source, profile, send_body)
                archive = game_history_archive(source, profile, money, story=view == "story")
                if archive is None:
                    self.send_error(404)
                    return
                data = json.dumps(archive, ensure_ascii=False, indent=2).encode()
                mime = "application/json"
            except (OSError, ValueError, sqlite3.Error):
                self.send_error(503)
                return
            finally:
                slot.release()
        elif path in self.STATIC:
            file, mime = self.STATIC[path]
            data = (HERE / file).read_bytes()
        else:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", mime + "; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        # Snapshots are a few hundred KB of JSON; compress them for phones on
        # the public proxy, where an uncompressed load can outlast the refresh.
        compressible = len(data) > 1024
        if compressible:
            self.send_header("Vary", "Accept-Encoding")
        if compressible and accepts_gzip(self.headers.get("Accept-Encoding", "")):
            data = gzip.compress(data, compresslevel=5)
            self.send_header("Content-Encoding", "gzip")
        self.end_response(len(data))
        if send_body:
            self.wfile.write(data)

    def do_GET(self):
        self.respond(True)

    def do_HEAD(self):
        self.respond(False)

    def log_message(self, fmt, *args):
        if not self.path.startswith(("/api/", self.PREFIX + "/api/")):
            super().log_message(fmt, *args)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--port", type=int, default=8802)
    parser.add_argument("--dump", action="store_true")
    parser.add_argument("--root", help="checkout whose .local holds the game database and runs "
                        "(default: STONEAGE_ROOT, or inferred from this file's location)")
    args = parser.parse_args()
    if args.root:
        set_root(args.root)
    if args.dump:
        json.dump(snapshot(), sys.stdout, ensure_ascii=False)
        return
    server = ThreadingHTTPServer(("127.0.0.1", args.port), Handler)
    print(f"Stoneage dashboard listening on 127.0.0.1:{args.port}", flush=True)
    try:
        server.serve_forever()
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
