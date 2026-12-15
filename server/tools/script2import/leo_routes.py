"""Assemble #1204 offline. Preserve each departure, even for shared search points."""
import argparse
import hashlib
import json
from pathlib import Path

from dana_materials import BATCH, read

BASE = "694e85b099daf35a4a279169f9c358fea09b150f777107ba9bd3001668f5dbce"
FOLDER = "尼斯大陆任务 › 北岛任务 › 找里奥系列"
SOURCE = Path("【任务脚本】/【尼斯大陆任务】/北岛任务/找里奥系列")
PAIR = "s2-1ded12893ef0"
NINE = "s2-28eab034b89f"
REPAIRS = {
    PAIR: ("⑸-⑹找里奥（萨村）", "cc6fc1c738f0938c014ad3da29d23f08b50b8f9e665d8d2b9c2c3edf2fe4c98f"),
    NINE: ("⑼找里奥（霍村）", "59ec7a628d377eb547436cff4d9cee269b4ae707e1c6f368f5f3b569e4e9e4d1"),
}


def repair(root, key):
    title, sha = REPAIRS[key]
    path = SOURCE / (title + ".txt")
    raw = (root / path).read_bytes()
    if hashlib.sha256(raw).hexdigest() != sha:
        raise ValueError(f"unreviewed source {key}")
    steps, lines = [], []
    for line, text in enumerate(raw.decode().splitlines(), 1):
        if key == PAIR:
            # Let pathfinding bridge blocked intermediate points on this map.
            if 41 <= line <= 44 or 51 <= line <= 57:
                continue
            if line == 58:
                text = "坐标 658 601"
        for command in text.replace("100坐标", "100\n坐标").splitlines():
            op, *args = command.split()
            if op == "对话":
                continue
            step = {"坐标": ["movement.walk_to", *args],
                    "地图": ["movement.wait_map", *args, "3"],
                    "切换地图": ["movement.take_exit", *args],
                    "暂停": ["flow.pause", "先在第5站找里奥，若没找到可前往第6站"],
                    "结束": ["flow.finish"]}[op]
            steps.append(step)
            lines.append(line)
    start = {"floor": int(steps[0][1]), "anchor": list(map(int, steps[1][1:]))}
    return dict(id=key, title=title, category="任务", **start, entries=[start],
                steps=steps, source_lines=lines,
                contract=dict(status="待确认", requires={"at": start}, consumes={}, produces={}))


def build(base, batch, root):
    data = read(base, BASE)
    programs = data["programs"]
    installed = {p["id"] for p in programs}
    routes = [p for p in read(batch, BATCH)["programs"]
              if "找里奥" in p["title"] and p["id"] not in installed]
    routes.extend(repair(root, key) for key in REPAIRS)
    for p in routes:
        floor = int(next(s[1] for s in reversed(p["steps"]) if s[0] == "movement.wait_map"))
        x, y = map(int, p["steps"][-2][1:])
        p["folder"] = FOLDER
        hint = "第5站（657,629）暂停，没找到请点继续。第6站原点（661,603）不可达，停在附近搜索。" if p["id"] == PAIR else ""
        p["purpose"] = (f"从地图{p['floor']}（{p['anchor'][0]},{p['anchor'][1]}）出发。"
                        f"{hint}到地图{floor}（{x},{y}）后自行找里奥。仅带路，不自动交换。")
        p["contract"]["produces"] = {"at": {"floor": floor, "anchor": [x, y]}}
        p["contract"]["evidence"] = "仅带路，需自行确认里奥是否在场。"
    programs.extend(sorted(routes, key=lambda p: p["title"]))
    source_ids = {"s2-" + hashlib.sha256(p.relative_to(root).as_posix().encode()).hexdigest()[:12]
                  for p in (root / SOURCE).glob("*.txt")}
    if (len(routes) != 13 or len(source_ids) != 17 or
            len({p["id"] for p in programs}) != len(programs) or
            source_ids != {p["id"] for p in programs if p.get("folder") == FOLDER}):
        raise ValueError("unexpected Leo route inventory")
    return json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("base", "batch", "root", "output"):
        parser.add_argument(name, type=Path)
    args = parser.parse_args()
    payload = build(args.base, args.batch, args.root)
    with args.output.open("xb") as out:
        out.write(payload)
    print(hashlib.sha256(payload).hexdigest())
