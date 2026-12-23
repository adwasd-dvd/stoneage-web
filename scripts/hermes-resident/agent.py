"""No planner and no constructed tool calls. Hermes owns the conversation."""

import json
import os
import pathlib
import resource
import sys
import threading

from agent.background_review import spawn_background_review_thread
from run_agent import AIAgent
from tools.memory_tool_store import MemoryStore
from tools.registry import registry


def log(tag, *args):
    print(tag, *args, flush=True)


lock = threading.Lock()


def game(args, **kw):
    with lock:
        a = args.get("action")
        span = args.get("minutes", 0)
        if (
            not isinstance(a, str)
            or a not in actions
            or type(span) != int
            or not 0 <= span <= 60
            or (span == 0 and a != "status")
        ):
            return '{"error":"invalid game command"}'
        if a == "status":
            return json.dumps(state, ensure_ascii=False)
        if not online or state["minute"] >= deadline:
            return '{"error":"observation window closed"}'
        m = min(span, deadline - state["minute"])
        log("PLAY", a, m)
        nxt = json.loads(sys.stdin.readline())
        state.clear()
        state.update(nxt)
        return json.dumps(nxt, ensure_ascii=False)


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
    "description": "游戏实操并观察结果。auto 渔村 STW 自动跨级练级；stage 适级分段脚本；route 当前可用本地任务脚本；market 从本村、村口或医院去市场按商店规则卖余货，成交后仍在市场；forage 按资格去村口采猎获取肉；resume 按条件恢复原任务断点；return 从医院或市场步行出门，野外正常回村可能耗羽毛；clinic 村内就医；points 按常规规则分配尚未使用的属性点；stop 非战斗时停止自己的自动或分段练级；equip 在非任务状态按资格调整战骑；wait 保持原任务；status 读取。minutes 指观察的游戏分钟，1到60。已有任务不能抢占，主动停止后可以重新决策，拒绝不耗时。",
    "parameters": {
        "type": "object",
        "properties": {
            "action": {"type": "string", "enum": actions},
            "minutes": {"type": "integer", "minimum": 0, "maximum": 60},
        },
        "required": ["action", "minutes"],
        "additionalProperties": False,
    },
}
registry.register(name="stoneage", toolset="stoneage", schema=schema, handler=game)
home = pathlib.Path(os.environ["HERMES_HOME"])


def session():
    a = AIAgent(
        base_url=os.environ["BASE_URL"],
        api_key=os.environ["TRIAL_KEY"],
        provider="custom",
        api_mode="codex_responses",
        model="gpt-6-luna",
        enabled_toolsets=["memory", "skills", "stoneage"],
        skip_context_files=True,
        skip_background_review=True,
        quiet_mode=True,
        max_iterations=9,
        save_trajectories=False,
    )
    a.tools = [
        d
        for d in a.tools
        if d["function"]["name"]
        in {"memory", "skills_list", "skill_manage", "skill_view"}
    ] + [{"type": "function", "function": schema}]
    a.valid_tool_names = {d["function"]["name"] for d in a.tools}
    if a.valid_tool_names != {
        "stoneage",
        "memory",
        "skills_list",
        "skill_manage",
        "skill_view",
    }:
        raise RuntimeError("unexpected Hermes tools")
    return a


def metrics(k):
    files = [
        x
        for sub in ("memories", "skills", ".curator_backups", "logs")
        for x in (home / sub).rglob("*")
        if x.is_file() and not x.is_symlink()
    ]
    st = MemoryStore()
    st.load_from_disk()
    used = resource.getrusage(resource.RUSAGE_SELF)
    log(
        "PROFILE",
        k,
        len(st.memory_entries),
        len(st.user_entries),
        sum(x.name == "SKILL.md" for x in files),
        sum(x.stat().st_size for x in files),
        used.ru_maxrss,
        round(used.ru_utime + used.ru_stime, 2),
    )


log("ONLINE")
online = False
history = []
for line in sys.stdin:
    msg = json.loads(line)
    if msg.get("end"):
        break
    phase = msg["phase"]
    if not history or msg["reset"]:
        history = []
        a = session()
    state = msg["state"]
    deadline = msg["until"]
    online = True
    q = (
        f"你是石器世界的一位长期居民。自定目标，用游戏工具自主发展，重视升级、收支、安全和时间成本。参考自己的技能和记忆。执行行动，按实际反馈反省纠错，自主决定哪些方法值得沉淀为可复用技能、哪些旧经验应改写或淘汰。不要虚构进展。每轮用简短中文总结。游戏时钟本轮最多到第{deadline}分钟，到时不再尝试操作。当前状态："
        + json.dumps(state, ensure_ascii=False)
    )
    r = a.run_conversation(q, conversation_history=history)
    online = False
    history = r["messages"]
    calls = []
    for x in history:
        if x.get("role") == "user":
            calls = []
        for tc in x.get("tool_calls") or []:
            calls.append(tc["function"]["name"])
    log("TRACE", phase, bool(r["completed"]), ",".join(calls))
    metrics(phase)
    if msg.get("review"):
        log("REVIEW", phase)
        target, _ = spawn_background_review_thread(
            a, history, review_memory=True, review_skills=True
        )
        thread = threading.Thread(target=target)
        thread.start()
        thread.join()
        metrics(phase)
    log("TURN", phase, state["minute"])
