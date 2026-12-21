"""Offline census for #2540. Classifications never authorize execution."""

import argparse
import csv
import hashlib
import json
import re
from collections import Counter, defaultdict
from pathlib import Path

# Pin both the compiled library and the local prompt context. ASSA msg/print
# often become empty steps, while a sea gate can synthesize a pause.
LIBRARY = "86197d2af4f1ce882ba5d875878f0fa8c27d8a847f1c7ca68c9e72e27f3717d4"
SOURCES = "8766ad604e31985262d8a59f6e1a486a15d880215444a0a3e6a79a421df2d311"

# Human hand-off and resident acceptance criteria. A hint alone never proves
# a fight, turn-in, purchase or a safe choice.
POLICY = {
    "守桥": ("仅已适配守卫可倒计时，允许取消", "确认守卫在场和可战，临时停逃跑，战后恢复并核通行"),
    "收费": ("出发前确认预算，沿用原生收费门", "核版本、余款、单次扣费和实际落点，禁止重复支付"),
    "挑战": ("确认挑战对象和战宠，保留手动", "绑定目标和胜利条件，失败冷却，未验胜利不接续"),
    "战后领取": ("战胜后核对话与奖励", "核战果、交互对象、奖励入袋和任务标记，缺证不续"),
    "对话交付": ("按当前对话核对交付", "核本轮窗口和任务状态变化，禁止重复提交"),
    "搜索": ("目标未出现时再选下一站", "核目标可见性和搜索范围，已找到即停，重试有上限"),
    "练级": ("确认等级、遇敌和下一练级点", "核指定对象等级、续航和下一段可达性"),
    "路线选择": ("按当前目的选择停留或下一段", "核目标和资源，仅目标一致时改道"),
    "任务前置": ("检查接取或完成标记", "查任务进度与道具，先补前置"),
    "物品准备": ("逐格核对，保留受保护物品", "校验实际空位和指定栏，禁止擅自丢弃或覆盖"),
    "宠物准备": ("确认技能、出战和宠栏", "核目标技能与锁定状态，缺宠先补足"),
    "装备准备": ("核装备及所需精灵", "核实际穿戴和技能，不能只查库存"),
    "资金": ("确认可用余额和用途", "扣除周转储备再核缺口，未授权不花钱"),
    "起点": ("核记录点和实际位置", "核落点和移动方式，不能盲目重登"),
    "捕捉准备": ("核魅力、捉宠设置和空位", "核目标、属性、可用宠栏，未达标停止捕捉"),
    "组队": ("确认队伍和角色", "核队长身份、队伍及成员就绪状态"),
    "设置": ("核本人配置，保留手动", "使用任务内临时设置并恢复，不代改账号和物品策略"),
    "人工选择": ("保留输入和取消", "缺少明确目标或选择时停止"),
    "失败恢复": ("检查失败原因后决定重试", "保留断点，核失败原因、代价和重试上限"),
    "待核": ("保持暂停", "停止并记录缺失条件"),
}

# Match prompts and predicates, never filenames or script titles. Only the
# purpose of each pause is classified, even when a single route has several.
RULES = [
    (r"手动打过PC团|打败他对话|蛙王.*拿玉", "战后领取", "需先胜利再取得任务物或宠物"),
    (r"拿到水怪|取得年兽宝宝|已经接了金虎", "任务前置", "确认任务或奖励状态"),
    (r"手动打完|打过守灵者|BOSS到了|打过NPC|打完近藏|打败宫本", "挑战", "需核守卫、首领或放行条件"),
    (r"领取|去拿文件|接完任务|还给老头", "对话交付", "需接取、领取或交还"),
    (r"奇特的石头|没有找到|搜寻下一目标|没找到可前往", "搜索", "目标未找到才继续"),
    (r"自动逃跑和快速战斗|设置好补血|火把有一小时时限", "设置", "战斗或道具策略待确认"),
    (r"lv(5|10)|遇多一点|挂70|挂120|挂更多", "练级", "等级或练级强度分段"),
    (r"此坐标|训兽戒指|打铁|红珊瑚", "路线选择", "目的地或采集目标可选"),
    (r"朋友带|寻找挂机队伍|队长", "组队", "检查同行或入队条件"),
    (r"魅力.*抓到", "捕捉准备", "原提示要求人物魅力和捕捉条件"),
    (r"石币不足", "资金", "余额门槛"),
    (r"学好料理|料理技能|加工技能|学了加工", "宠物准备", "料理或加工技能前置"),
    (r"没有装备太阳|没有猛毒", "装备准备", "饰品或武器精灵前置"),
    (r"清空道具|清空1-|项链放在|杉环|钻石采集证|需准备材料", "物品准备", "指定栏、材料或背包要求"),
    (r"可能你是挂掉|^label\s+\.err\.", "失败恢复", "异常出口或战败偏航"),
    (r"纪录在渔村|记录点运行|纪录在水城", "起点", "回程地点或出发条件"),
]


def bridge(steps, pc, floor):
    # Mirror script_bridge.go and the repeated waypoint in
    # TestScriptBridgeLibraryBranches. Never match a generic NPC prompt.
    if pc < 2 or pc + 2 >= len(steps):
        return False
    at, branch, _, label, to = steps[pc-2:pc+3]
    if (len(branch) != 5 or branch[:4] != ["inventory.branch_item", "104-105", "LIKE", "*太阳神*"]
            or not branch[4] or label != ["flow.mark", branch[4]]):
        return False
    if at == to and pc + 3 < len(steps):
        to = steps[pc+3]
    if at[:1] != ["movement.walk_to"] or to[:1] != ["movement.walk_to"]:
        return False
    ends = {
        ("100", "472", "296"): [("470", "303"), ("474", "303")],
        ("100", "472", "298"): [("472", "291")],
        ("200", "479", "506"): [("479", "508"), ("481", "513")],
        ("200", "479", "508"): [("479", "501"), ("479", "502")],
    }
    return tuple(to[1:]) in ends.get((floor, *at[1:]), [])


def classify(steps, pc, lines, line):
    # line is one-based and refers to the original, unsplit file.
    if not 1 <= line <= len(lines):
        raise ValueError("原行号越界")
    before = lines[max(0, line-5):line-1]
    after = " ".join(lines[line:line+3])
    previous = before[-1].strip() if before else ""
    hint = " ".join(steps[pc][1:])
    floor = next((t[1] for t in reversed(steps[:pc])
                  if len(t) >= 2 and t[0] == "movement.wait_map"), "")
    if bridge(steps, pc, floor):
        return "守桥", f"地图 {floor}，装备分支、标签及桥两端匹配"
    if (floor == "40" and "300石币" in hint and pc + 2 < len(steps)
            and steps[pc+1] == ["combat.escape_wild", "1"]
            and steps[pc+2][:2] in [["movement.wait_map", m] for m in ("31301", "31401", "31501")]):
        return "收费", "海底关卡导入标记，300 石币与出口地图匹配"
    if not re.match(r"^(?:pause\b|暂停)", lines[line-1].strip(), re.I):
        raise ValueError("原行与暂停不符")
    if re.search(r"check\s+人物,魅力", after, re.I):
        return "捕捉准备", "后续判断人物魅力"
    if "学了加工" in previous and "预留" in previous:
        return "宠物准备", "需加工宠和空位，随后选择配方"
    if re.search(r"input\s+@", after, re.I):
        if "队长" in after:
            return "组队", "后续输入队长"
        return "人工选择", "后续要求输入参数"
    if re.match(r"^say\s", previous, re.I) and any("手动点击对话框" in s for s in lines[:4]):
        return "对话交付", "开头声明手动对话，本步紧接发言"
    # Use nearby context only for empty hints and known indirect prompts.
    text = hint or previous
    if not text or text.startswith(("延迟", "msg @", "print 若没问题")) or "它不在" in text:
        text = " ".join(before)
    for regex, kind, evidence in RULES:
        if re.search(regex, text, re.I):
            return kind, evidence
    return "待核", "证据不足"


def source_paths(stw, assa):
    paths = {}
    for root, prefix, suffix in [(stw, "s2-", ".txt"), (assa, "assa-", ".asc")]:
        for path in root.rglob("*"):
            if path.suffix.lower() != suffix or not path.is_file():
                continue
            key = prefix + hashlib.sha256(path.relative_to(root).as_posix().encode()).hexdigest()[:12]
            if key in paths:
                raise ValueError("原始路径摘要冲突")
            paths[key] = path
    return paths


def decode(raw):
    for encoding in ("utf-8-sig", "gb18030", "big5"):
        try:
            return raw.decode(encoding).splitlines()
        except UnicodeDecodeError:
            pass
    raise ValueError("原文件解码失败")


def catalog(raw, paths):
    if hashlib.sha256(raw).hexdigest() != LIBRARY:
        raise ValueError("程序库版本变化，请重新核对")
    programs = json.loads(raw)["programs"]
    if len(programs) != 998 or len({p["id"] for p in programs}) != 998:
        raise ValueError("程序总数或唯一性异常")
    digest = hashlib.sha256()
    rows = []
    for program in programs:
        key, steps = program["id"], program["steps"]
        pcs = [i for i, step in enumerate(steps) if step[:1] == ["flow.pause"]]
        if not pcs:
            continue
        # STW segment identifiers append a part number to the source ID.
        source_id = re.sub(r"-[0-9]+$", "", key) if key.count("-") == 2 else key
        if source_id not in paths:
            raise ValueError(f"{key} 原文件缺失")
        source = paths[source_id].read_bytes()
        digest.update(key.encode())
        digest.update(hashlib.sha256(source).digest())
        lines = decode(source)
        for pc in pcs:
            line = program["source_lines"][pc] if "source_lines" in program else pc + 1
            kind, evidence = classify(steps, pc, lines, line)
            human, resident = POLICY[kind]
            level = "提示意图，动作待验"
            if kind in ("守桥", "收费"):
                level = "结构匹配"
            elif kind == "待核":
                level = "需人工核实"
            rows.append({
                "来源": "STW" if key.startswith("s2-") else "ASSA",
                "程序ID": key, "PC从零起": pc, "原行": line, "分类": kind,
                "依据": evidence, "真人建议": human, "居民续接条件": resident,
                "核验级别": level,
            })
    if digest.hexdigest() != SOURCES:
        raise ValueError("原始文件版本变化，请重新核对")
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("library", "stw", "assa"):
        parser.add_argument(name, type=Path)
    parser.add_argument("--csv", type=Path, help="本地明细，须为新路径")
    args = parser.parse_args()
    rows = catalog(args.library.read_bytes(), source_paths(args.stw, args.assa))
    by_script = defaultdict(set)
    for row in rows:
        by_script[row["程序ID"]].add(row["分类"])
    counts = Counter(next(iter(k)) if len(k) == 1 else "混合" for k in by_script.values())
    print("按程序", dict(sorted(counts.items())))
    for source in ("STW", "ASSA"):
        selected = [r for r in rows if r["来源"] == source]
        print(source, len({r["程序ID"] for r in selected}), "个程序，", len(selected), "处")
        print(dict(sorted(Counter(r["分类"] for r in selected).items())))
    if args.csv:
        with args.csv.open("x", encoding="utf-8-sig", newline="") as output:
            writer = csv.DictWriter(output, fieldnames=list(rows[0]))
            writer.writeheader()
            writer.writerows(rows)


if __name__ == "__main__":
    main()
