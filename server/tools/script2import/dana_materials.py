"""Build the reviewed #763 candidate from two local libraries, without activating it."""
import argparse
import hashlib
import json
from pathlib import Path

BASE = "697f9e9962f6e29bbf75a21d905c2b45e600cb4a61dedc3bed07a6e989614ace"
BATCH = "876aa6f4be59b2c76c3185ec8c609840efee850ca50eaec81cee708e9d71f06c"
SHELL10 = "s2-71b59fd52761"
SHELL11 = "s2-d0b41a569350"
CRYSTAL = "s2-0c128f0efba2"


def read(path, digest):
    data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() != digest:
        raise ValueError(f"unreviewed input {path.name}")
    return json.loads(data)


def build(base, batch):
    data = read(base, BASE)
    ids = {SHELL10, SHELL11, CRYSTAL, *(f"{CRYSTAL}-{i}" for i in range(1, 4))}
    new = {p["id"]: p for p in read(batch, BATCH)["programs"] if p["id"] in ids}
    if new.keys() != ids or ids.intersection(p["id"] for p in data["programs"]):
        raise ValueError("missing or already installed routes")

    # Both shells drop at the same waypoint. Preserve each script's own
    # source line numbers and finish opcode, including for the shorter trip.
    prefix = new[SHELL10]["steps"][:-1]
    other = new[SHELL11]
    if prefix != other["steps"][:len(prefix)] or other["steps"][-1] != ["flow.finish"]:
        raise ValueError("unexpected shell detour")
    for key in ("steps", "source_lines"):
        other[key] = other[key][:len(prefix)] + other[key][-1:]
    for key, foe, item in [(SHELL10, "石龟", "千年龟的壳"), (SHELL11, "加克拉", "未知的壳")]:
        p = new[key]
        p["folder"] = "打素材系列脚本 › 壳骨鳞石"
        p["purpose"] = (
            "从达那长老家（19,36）到巴拿姆地下洞窟（16,7）。"
            f"到站即停，请自行开启原地遇敌打{foe}，可掉落{item}。请预留两个背包空位。"
        )
        p["contract"]["produces"] = {"at": {"floor": 30508, "anchor": [16, 7]}}
        p["contract"]["evidence"] = "隔离双端到站，原生遇敌表有目标掉落。"
    p = new[CRYSTAL]
    p["folder"] = "打素材系列脚本 › 花叶水晶"
    p["title"] = "水晶11（达那）· 仅带路到深红1楼"
    p["purpose"] = (
        "从达那长老家（19,36）到深红洞窟1楼（25,17）。守人要求65级和任务进度4。"
        "原版水晶11路线，本站未确认掉落梦幻级的水晶。"
    )
    p["contract"]["evidence"] = "隔离双端到站，仅带路。"
    data["programs"].extend(new.values())
    return json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("base", "batch", "output"):
        parser.add_argument(name, type=Path)
    args = parser.parse_args()
    payload = build(args.base, args.batch)
    with args.output.open("xb") as out:
        out.write(payload)
    print(hashlib.sha256(payload).hexdigest())
