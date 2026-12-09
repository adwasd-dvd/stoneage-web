// 宠物融合（#584）客户端纯逻辑的单元测试。运行：node client/test/petfusion.test.ts
import { eggLines, fusionBlocked, fusionReply, togglePick } from "../src/petfusion.ts";
import type { PetInfo } from "../src/proto.gen.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

// 依序点选：主宠、副宠1、副宠2；再点一次取消，后面的往前补；最多三只
let picks: number[] = [];
picks = togglePick(picks, 2); picks = togglePick(picks, 0);
ok(fusionReply(picks) === "3|1|0", `两只回传 "3|1|0"：${fusionReply(picks)}`);
picks = togglePick(picks, 4);
ok(fusionReply(picks) === "3|1|5", `三只回传 "3|1|5"：${fusionReply(picks)}`);
ok(togglePick(picks, 1).length === 3, "最多三只");
picks = togglePick(picks, 2);
ok(fusionReply(picks) === "1|5|0", `取消主宠后副宠往前补：${fusionReply(picks)}`);
ok(fusionReply([3]) === null, "不到两只不能回传");

// 宠物蛋、融合宠、邮件中、骑乘中不能选
const pet = (o: Partial<PetInfo>) => ({ state: "rest", ...o }) as PetInfo;
ok(fusionBlocked(pet({ egg: { feeds: 40, wait: 0, nutrient: [] } })) === "宠物蛋", "宠物蛋不能选");
ok(fusionBlocked(pet({ fused: true })) === "融合宠", "融合宠不能选");
ok(fusionBlocked(pet({ state: "mail" })) === "邮件中", "邮件中不能选");
ok(fusionBlocked(pet({ state: "ride" })) === "骑乘中", "骑乘中不能选");
ok(fusionBlocked(pet({ state: "battle" })) === "", "出战中的可以选（服务端会把出战格清掉）");

// 宠物蛋状态：倒数到 0 就显示可以喂
const egg = { feeds: 12, wait: 125, nutrient: [0, 25, 50, 0] };
let lines = eggLines(egg, 0).map((l) => l.text);
ok(lines[0] === "宠物蛋：还要喂食 12 次" && lines[1] === "2分5秒后可以喂食", `刚收到：${lines.join(" / ")}`);
ok(lines[2] === "营养 体0 腕25 耐50 敏0", `营养值：${lines[2]}`);
lines = eggLines(egg, 65_500).map((l) => l.text);
ok(lines[1] === "1分0秒后可以喂食", `过了 65 秒：${lines[1]}`);
const ready = eggLines(egg, 125_000);
ok(ready[1].ready && ready[1].text === "现在可以喂食营养剂", `倒数完：${ready[1].text}`);

if (fail) { console.log(`${fail} 项失败`); process.exit(1); }
console.log("全部通过");
