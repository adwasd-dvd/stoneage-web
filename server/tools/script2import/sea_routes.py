"""Build an offline #1210 candidate. Legacy button presses never authorize payment."""
import argparse
import hashlib
import json
from pathlib import Path

from dana_materials import BATCH, read

BASE = "1fed3a2cf3b8726dda90f13fa5792e2d9c1fea38c9ac5ee7d49c463df80c71b9"
# Each group shares a physical toll and the same path after landing.
CROSSINGS = {
    31301: (5000, [13, 2], ["ec2677588d7b", "9cefd2582c82", "8c65816a0118"]),
    31401: (1300, [1, 9], ["76629b01e337", "d7e9a1734fec", "4904dee9c8af"]),
    31501: (3100, [11, 18], ["8d54501c95eb", "034dceffba76", "194e75b3b487"]),
}


def build(base, batch):
    data = read(base, BASE)
    src = {p["id"]: p for p in read(batch, BATCH)["programs"]}
    programs = data["programs"]
    for landing, (village, point, ids) in CROSSINGS.items():
        for suffix in ids:
            key = "s2-" + suffix
            p = src[key]
            first, gate, last = [src[key + "-" + str(i)] for i in range(1, 4)]
            if (p.pop("segments") != [first["id"], gate["id"], last["id"]] or
                    first["contract"]["produces"]["at"] != {"floor": 40, "anchor": point} or
                    gate["floor"] != 40 or gate["anchor"] != point or last["floor"] != landing or
                    last["contract"]["produces"]["at"]["floor"] != village):
                raise ValueError(f"unexpected crossing {key}")
            # A plain interpreter stops before the gate. Only an explicitly
            # reviewed native route may replace this pause with a paid step.
            p.pop("legacy_notes", None)
            p["steps"] = (first["steps"][:-1] + [["flow.pause", "单人通关需要300石币"]] +
                          last["steps"])
            p["source_lines"] = (first["source_lines"][:-1] + [gate["source_lines"][0]] +
                                 last["source_lines"])
            p["folder"] = "村庄交通 › 海底关卡"
            p["purpose"] = f"{p['title']}。请单人出发，海底关卡通行费300石币，过关后继续到村。"
            c = p["contract"]
            c["requires"]["gold"] = c["consumes"]["gold"] = 300
            c["evidence"] = "进关和出关分段验证，需核对通行费和衔接。"
            programs.append(p)
    if len({p["id"] for p in programs}) != len(programs):
        raise ValueError("duplicate route")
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
