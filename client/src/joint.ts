// 合击（BY）的出手排程与伤害分配，不碰画面，方便单元测试。
// 对照原版客户端 ATT_SYNCHRONOUS：全组同时走到目标面前，等最后一人到达；
// 第一人先出手，每一下的命中帧放出下一人（出手互相重叠）；每人打完自己就走回去；
// 非最后一下只让目标定住（HIT_STOP），最后一下才带合计伤害，才有击退、倒下或击飞。

/** 每位参加者在画面上的三段动作；回 true 表示这一段播完 */
export interface JointActor {
  walk(now: number): boolean;
  /** 出手；命中帧时呼叫 impact（最多一次）。回 true 表示攻击动作播完 */
  swing(now: number, impact: (now: number) => void): boolean;
  back(now: number): boolean;
}

type Phase = "walk" | "wait" | "swing" | "back" | "done";

/** 把一组参加者排成一步：回 true 表示全组都回到原位 */
export function jointRunner(actors: JointActor[], onImpact: (k: number, now: number) => void): (now: number) => boolean {
  const phase: Phase[] = actors.map(() => "walk");
  const impacted = actors.map(() => false);
  const release = (k: number) => { if (k < actors.length && phase[k] === "wait") phase[k] = "swing"; };
  let released = false;
  return (now) => {
    actors.forEach((a, k) => { if (phase[k] === "walk" && a.walk(now)) phase[k] = "wait"; });
    if (!released) {
      if (!phase.every((p) => p === "wait")) return false;
      released = true;
      release(0);
    }
    for (let k = 0; k < actors.length; k++) {
      if (phase[k] === "swing") {
        const done = actors[k].swing(now, (at) => {
          if (impacted[k]) return;
          impacted[k] = true;
          onImpact(k, at);
          release(k + 1);
        });
        if (done) {
          if (!impacted[k]) { impacted[k] = true; onImpact(k, now); release(k + 1); }
          phase[k] = "back";
        }
      }
      if (phase[k] === "back" && actors[k].back(now)) phase[k] = "done";
    }
    return phase.every((p) => p === "done");
  };
}

export interface JointEvent { damage: number; petDamage: number; result: string }

/** 反射、陷阱、吸收、无效那几下不算进合计（BATTLE_Combo 的 react 分支） */
export const NOT_SUMMED = new Set(["reflect", "trap", "absorb", "vanish"]);

/**
 * 合计伤害与由谁结算：present[k] 是第 k 位能在画面上演出的参加者。
 * 最后一位不在画面上（gone）时，由最后一位在场的人带出合计伤害；
 * 一位都不在时 final 为 -1，合计伤害仍要直接显示在目标上。
 */
export function jointTotals(group: JointEvent[], present: boolean[]): { sum: number; petSum: number; final: number } {
  let sum = 0, petSum = 0;
  for (const e of group) {
    if (NOT_SUMMED.has(e.result)) continue;
    sum += e.damage;
    petSum += e.petDamage;
  }
  return { sum, petSum, final: present.lastIndexOf(true) };
}
