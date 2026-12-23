"""The game tool schema is also the source of its validation limits."""

actions = [
    "status",
    "auto",
    "stage",
    "stop",
    "points",
    "route",
    "clinic",
    "market",
    "forage",
    "resume",
    "return",
    "equip",
    "wait",
]
schema = {
    "name": "stoneage",
    "description": "游戏实操并观察结果。auto 渔村 STW 自动跨级练级；stage 适级分段脚本；route 当前可用本地任务脚本；market 从本村、村口或医院去市场按商店规则卖余货，成交后仍在市场；forage 按资格去村口采猎获取肉；resume 按条件恢复原任务断点；return 从医院或市场步行出门，野外正常回村可能耗羽毛；clinic 村内就医；points 按常规规则分配尚未使用的属性点；stop 非战斗时停止自己的自动或分段练级；equip 在非任务状态按资格调整战骑；wait 保持原任务；status 读取不推进时间，仍填 1。minutes 指观察的游戏分钟，1到60。已有任务不能抢占，主动停止后可以重新决策，拒绝不耗时。",
    "parameters": {
        "type": "object",
        "properties": {
            "action": {"type": "string", "enum": actions},
            "minutes": {"type": "integer", "minimum": 1, "maximum": 60},
        },
        "required": ["action", "minutes"],
        "additionalProperties": False,
    },
}


def validate(args):
    action = args.get("action")
    span = args.get("minutes")
    bounds = schema["parameters"]["properties"]["minutes"]
    if not isinstance(action, str) or action not in actions:
        return "action"
    if type(span) is not int or not bounds["minimum"] <= span <= bounds["maximum"]:
        return "minutes"
    return ""
