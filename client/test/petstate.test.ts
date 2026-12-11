// 宠物页状态选择与自动换宠设定的单元测试（#623）。运行：node client/test/petstate.test.ts
import { clampSwap, defaultPetSwap, flagsLabel, petFlags, planChange, restNote, swapConfig } from "../src/petstate.ts";
import type { PetInfo } from "../src/proto.gen.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const pet = (slot: number, o: Partial<PetInfo> = {}): PetInfo => ({
  slot, name: "虎", freeName: "", sprite: 1, level: 20, exp: 0, nextExp: 1, hp: 100, maxHp: 100, atk: 1, def: 1, agi: 1, loyalty: 100,
  attrs: [], trans: 0, maxSkill: 3, skills: [], state: "rest", canRename: true, rideable: true, items: [], guard: false,
  ext: undefined as never, rideInfo: "ok", ...o,
});
const ctx = (pets: PetInfo[], battle = -1, ride = -1) => ({ pets, battle, ride });

// 先出战、再骑同一只：服务端 state 只写 ride，要靠 battle / ride 格位认出"两个都是"
{
  const p = pet(0, { state: "ride" });
  const f = petFlags(p, 0, 0);
  ok(f.battle && f.ride, "同一格既是 battle 又是 ride 时两个标记都成立");
  ok(flagsLabel(f) === "战斗+乘骑", "同时出战与乘骑时状态写 战斗+乘骑");
  const g = petFlags(pet(1, { state: "ride" }), -1, 1);
  ok(!g.battle && g.ride && flagsLabel(g) === "乘骑", "只骑乘的写 乘骑");
  ok(flagsLabel(petFlags(pet(2, { state: "standby" }), -1, -1)) === "待机", "待机");
  ok(flagsLabel(petFlags(pet(3), -1, -1)) === "休息", "休息");
}

// 顺序：先出战再骑允许；反过来（骑着再选战斗）被挡
{
  const p = pet(0, { state: "battle" });
  const plan = planChange(p, "ride", ctx([p], 0, -1));
  ok(plan.kind === "ride", "出战的宠物可以再骑上去");
  const mounted = pet(0, { state: "ride" });
  const rev = planChange(mounted, "battle", ctx([mounted], -1, 0));
  ok(rev.kind === "notice", "骑着的宠物不能再选成战斗（原版 KS 拒绝）");
  const both = planChange(mounted, "battle", ctx([mounted], 0, 0));
  ok(both.kind === "none", "已经同时出战的再点战斗不发请求");
  ok(planChange(mounted, "ride", ctx([mounted], 0, 0)).kind === "ride", "再点乘骑就下来");
  ok(planChange(mounted, "standby", ctx([mounted], 0, 0)).kind === "notice", "骑着的不能待机");
  const r = planChange(mounted, "rest", ctx([mounted], 0, 0));
  ok(r.kind === "state" && r.state === "rest", "休息：服务端先下骑");
  ok(restNote(mounted, 0, 0) !== "" && restNote(mounted, -1, 0) === "", "同时出战的下骑后提示还在出战");
}

// 出战、待机、骑乘的限制
{
  const down = pet(0, { hp: 0 });
  ok(planChange(down, "battle", ctx([down])).kind === "notice", "倒下的不能出战");
  const standbys = [1, 2, 3, 4].map((i) => pet(i, { state: "standby" }));
  const p = pet(0);
  ok(planChange(p, "standby", ctx([p, ...standbys])).kind === "notice", "待机满 4 只不能再加");
  ok(planChange(standbys[0], "standby", ctx([p, ...standbys])).kind === "none", "已经待机的不重发");
  ok(planChange(p, "battle", ctx([p])).kind === "state", "休息的可以出战");
  const loose = pet(0, { loyalty: 80 });
  ok(planChange(loose, "ride", ctx([loose])).kind === "notice", "忠诚度不到 100 不能骑");
  const no = pet(0, { rideable: false, rideInfo: "no" });
  ok(planChange(no, "ride", ctx([no])).kind === "notice", "不能骑的种类提示");
  const other = pet(1, { state: "ride" });
  ok(planChange(p, "ride", ctx([p, other], -1, 1)).kind === "notice", "已经骑着别的宠物时先要下来（服务端遇到会直接下骑）");
  const egg = pet(0, { egg: { feeds: 0, wait: 0, nutrient: [] } });
  ok(planChange(egg, "battle", ctx([egg])).kind === "notice" && planChange(egg, "rest", ctx([egg])).kind === "none", "宠物蛋只能休息");
  const away = pet(0, { state: "mail" });
  ok(planChange(away, "rest", ctx([away])).kind === "notice", "邮件宠物不能改");
}

// 设定：夹值与 AssistConfig
{
  const s = clampSwap({ enabled: true, hp: 500, loyalty: -3, ride: true, byOrder: true });
  ok(s.hp === 95 && s.loyalty === 0 && s.enabled && s.ride && s.byOrder && s.down, "设定夹在服务端接受的范围内");
  const cfg = swapConfig(s);
  ok(cfg.t === "AssistConfig" && cfg.petSwap === true && cfg.petSwapHP === 95 && cfg.petSwapRide === true, "AssistConfig 带上自动换宠字段");
  ok(cfg.hunt === "" && !cfg.regularEncounters && cfg.petSwapOrder?.join() === "0,1,2,3,4", "其他辅助字段都关，按格位排");
  ok(swapConfig(defaultPetSwap()).petSwap === false && swapConfig(defaultPetSwap()).petSwapOrder?.length === 0, "预设关闭，自动排序时不带顺序");
  ok(clampSwap({}).hp === 30 && clampSwap({ hp: NaN }).hp === 30, "缺值和非数字回到预设");
}

if (fail) { console.log(`${fail} 个失败`); process.exit(1); }
