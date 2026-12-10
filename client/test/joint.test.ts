// 合击（BY）出手排程与合计伤害的单元测试。运行：node client/test/joint.test.ts
import { jointRunner, jointTotals, type JointActor } from "../src/joint.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

// 假的参加者：走 arrive 帧到达，出手后 hitAt 帧命中、swingLen 帧播完，走回去 backLen 帧
const log: string[] = [];
function actor(name: string, arrive: number, hitAt = 3, swingLen = 8, backLen = 4): JointActor {
  let swingAt = -1, backAt = -1;
  return {
    walk: (now) => now >= arrive,
    swing: (now, impact) => {
      if (swingAt < 0) { swingAt = now; log.push(`${now} ${name} swing`); }
      if (now - swingAt >= hitAt) impact(now);
      return now - swingAt >= swingLen;
    },
    back: (now) => {
      if (backAt < 0) { backAt = now; log.push(`${now} ${name} back`); }
      if (now - backAt >= backLen) { log.push(`${now} ${name} home`); return true; }
      return false;
    },
  };
}
const impacts: string[] = [];
const step = jointRunner([actor("A", 2), actor("B", 5), actor("C", 3)], (k, now) => impacts.push(`${now} ${k}`));
let frame = 0;
while (!step(frame) && frame < 200) frame++;
const at = (s: string) => Number((log.find((l) => l.endsWith(s)) ?? "-1").split(" ")[0]);

ok(at("A swing") === 5, `全组等最后一人（第 5 帧）到了才出手：${log.join(", ")}`);
ok(at("B swing") === at("A swing") + 3 && at("C swing") === at("B swing") + 3, "下一人在前一人的命中帧出手，不等动作播完");
ok(at("A back") < at("C swing") + 8, "每人打完自己就走回去，不等全组");
ok(at("A back") < at("B back") && at("B back") < at("C back"), "走回去的时间依出手顺序错开");
ok(impacts.length === 3 && impacts.map((s) => s.split(" ")[1]).join("") === "012", `每人命中一次、依序：${impacts.join(", ")}`);
ok(frame === at("C home"), "最后一人回到原位，这一步才结束");

// 动画没有命中帧（例如动画数据没到）：动作播完时也要放出下一人
{
  const seen: number[] = [];
  const s = jointRunner([actor("X", 0, 99, 4), actor("Y", 0)], (k) => seen.push(k));
  let f = 0;
  while (!s(f) && f < 100) f++;
  ok(seen.join(",") === "0,1" && f < 100, "没有命中帧也不会卡住");
}

// 合计伤害：反射、陷阱、吸收、无效不算；最后一位不在画面上时由最后在场的人带出合计
{
  const group = [
    { damage: 10, petDamage: 2, result: "normal" },
    { damage: 7, petDamage: 0, result: "reflect" },
    { damage: 20, petDamage: 3, result: "critical" },
  ];
  const all = jointTotals(group, [true, true, true]);
  ok(all.sum === 30 && all.petSum === 5 && all.final === 2, `合计 30/5，由第 3 位结算：${JSON.stringify(all)}`);
  const gone = jointTotals(group, [true, true, false]);
  ok(gone.sum === 30 && gone.final === 1, `最后一位不在画面上，合计仍是 30，由第 2 位结算：${JSON.stringify(gone)}`);
  ok(jointTotals(group, [false, false, false]).final === -1, "全都不在画面上时没有结算者（直接显示在目标上）");
}

if (fail) { console.log(`${fail} 项失败`); process.exit(1); }
