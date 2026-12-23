"""No planner and no constructed tool calls. Hermes owns the conversation."""

import json
import os
import pathlib
import resource
import sys
import threading

from agent.background_review import spawn_background_review_thread
from game_tool import schema, validate
from run_agent import AIAgent
from tools.memory_tool_store import MemoryStore
from tools.registry import registry


def log(tag, *args):
    print(tag, *args, flush=True)


lock = threading.Lock()


def game(args, **kw):
    with lock:
        error = validate(args)
        if error:
            log("INVALID", error)
            return json.dumps(
                {
                    "error": "minutes must be an integer from 1 to 60, use 1 for status"
                    if error == "minutes"
                    else "unknown action, choose a listed action"
                }
            )
        a, span = args["action"], args["minutes"]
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
