"""Join the source inventory and isolated world observations by native ID."""
import argparse
import csv
import json
from collections import Counter
from pathlib import Path


def unique(rows, key):
    result = {}
    for row in rows:
        name = row[key]
        if not name or name in result:
            raise ValueError(f"missing or duplicate {key}: {name}")
        result[name] = row
    return result


def summarize(candidates, observations):
    expected = {k for k, v in candidates.items() if v["result"] == "native"}
    if expected != set(observations):
        raise ValueError(f"native and tested ID sets differ by {len(expected ^ set(observations))}")
    prepared = {row.get("Prepared", False) for row in observations.values()}
    if len(prepared) > 1:
        raise ValueError("do not mix baseline and prequalified characters")
    for key, src in candidates.items():
        if key not in expected:
            yield [key, src["category"], src["status"], src["repairs"], "转换拦截",
                   "未启动", "未启动", src["reason"], "", "", ""]
            continue
        r = observations[key]
        if r["Category"] != src["category"]:
            raise ValueError(f"category mismatch for {key}")
        reached = (r["Panel"] and r["Trial"] and r["Human"] == r["Resident"] == "done"
                   and r["Target"][0] > 0 and r["Start"] != r["Target"]
                   and r["HumanEnd"] == r["ResidentEnd"] == r["Target"]
                   and not r["HumanCost"] and not r["ResidentCost"])
        if r["Both"] != reached:
            raise ValueError(f"inconsistent route evidence for {key}")
        if reached:
            outcome = "恢复后双端到站" if r["Resumes"] else "双端直接到站"
            if r.get("Prepared"):
                outcome = "预设等级及任务进度后双端到站"
        elif not r["Panel"]:
            outcome = "面板未注册"
        elif r["Human"] == "done":
            outcome = "仅面板结束" if r["Resident"] != "done" else "终点或资源待核"
        elif r["Resident"] == "done":
            outcome = "仅居民结束"
        else:
            outcome = "双方待核"
        yield [key, r["Category"], src["status"], src["repairs"], outcome,
               r["Human"], r["Resident"], r["Compile"] or r["Reason"],
               r["Resumes"], str(r["Start"]), str(r["Target"]) if r["Target"][0] else ""]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("inventory", type=Path)
    parser.add_argument("observations", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    with args.inventory.open(encoding="utf-8-sig", newline="") as f:
        candidates = unique(csv.DictReader(f), "id")
    with args.observations.open(encoding="utf-8") as f:
        results = unique((json.loads(line) for line in f), "ID")
    rows = list(summarize(candidates, results))
    with args.output.open("x", encoding="utf-8-sig", newline="") as f:
        writer = csv.writer(f)
        writer.writerow(["ID", "分类", "静态结果", "修正数", "路线结果", "真人面板",
                         "居民分派", "原因", "恢复次数", "起点", "编译终点"])
        for row in rows:
            writer.writerow(["'" + x if isinstance(x, str) and x.lstrip().startswith(("=", "+", "-", "@"))
                             else x for x in row])
    print(json.dumps(Counter(row[4] for row in rows), ensure_ascii=False))


if __name__ == "__main__":
    main()
