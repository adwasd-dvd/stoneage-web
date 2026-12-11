// 宠物页的状态选择与自动换宠设定的纯逻辑（不碰画面，方便单元测试，#623）。
// 规则照服务端（原版 GMSV lssproto_KS / SPET / FAMILY_RidePet）：
//   · 出战（KS）：倒下的不能出战，只能一只；骑着的宠物不能被选成出战（先出战、再骑才行）；
//   · 待命（SPET）：最多 4 只，骑着的不能待命；
//   · 骑乘：先出战再骑同一只允许，这只宠物就同时是出战与骑乘（本服有意保留的"卡骑战"，结算只算一次）；
//   · 休息：骑着的先下来再休息（服务端一起做）。
// 判断不过的在客户端先给提示，不发请求；真正的裁决仍在服务端。

import type { PetInfo } from "./proto.gen.ts";

export type PetTarget = "battle" | "ride" | "standby" | "rest";
export const MAX_STANDBY = 4;

export interface PetFlags { battle: boolean; ride: boolean; standby: boolean; away: boolean }

/** 服务端的 state 在骑着时只写 "ride"，出战与骑乘同时成立要看 Pets 里的 battle / ride 格位 */
export function petFlags(p: PetInfo, battleSlot: number, rideSlot: number): PetFlags {
  const ride = p.slot === rideSlot, battle = p.slot === battleSlot || (!ride && p.state === "battle");
  return { battle, ride, standby: !ride && !battle && p.state === "standby", away: p.state === "mail" };
}

export function flagsLabel(f: PetFlags): string {
  if (f.away) return "邮件";
  if (f.battle && f.ride) return "战斗+乘骑";
  if (f.ride) return "乘骑";
  if (f.battle) return "战斗";
  if (f.standby) return "待机";
  return "休息";
}

export type PetPlan =
  | { kind: "state"; state: "battle" | "standby" | "rest" }
  | { kind: "ride" }                 // PetRide：没骑时骑上，骑着时下来
  | { kind: "notice"; text: string } // 不发请求，只提示原因
  | { kind: "none" };                // 已经是这个状态

export interface PetContext { pets: PetInfo[]; battle: number; ride: number }

export function planChange(p: PetInfo, target: PetTarget, ctx: PetContext): PetPlan {
  const f = petFlags(p, ctx.battle, ctx.ride);
  if (f.away) return { kind: "notice", text: "邮件宠物飞出去了，不能改状态。" };
  if (p.egg && target !== "rest") return { kind: "notice", text: "宠物蛋只能休息。" };
  switch (target) {
    case "battle":
      if (f.battle) return { kind: "none" };
      if (f.ride) return { kind: "notice", text: "骑着的宠物不能再选成战斗。请先下骑、设成战斗，再骑上去。" };
      if (p.hp <= 0) return { kind: "notice", text: "倒下的宠物不能出战。" };
      return { kind: "state", state: "battle" };
    case "ride":
      if (f.ride) return { kind: "ride" }; // 再点一次就下来
      if (ctx.ride >= 0) return { kind: "notice", text: "已经骑着别的宠物，请先让它下来。" };
      if (!p.rideable) return { kind: "notice", text: p.rideInfo?.startsWith("need:") ? `这只宠物还不能骑：${p.rideInfo.slice(5)}` : "这种宠物不能骑乘。" };
      if (p.loyalty < 100) return { kind: "notice", text: "骑宠的忠诚度要 100。" };
      return { kind: "ride" };
    case "standby": {
      if (f.ride) return { kind: "notice", text: "骑着的宠物不能待机，请先让它下来。" };
      if (f.standby) return { kind: "none" };
      const others = ctx.pets.filter((q) => q.slot !== p.slot && q.state === "standby").length;
      if (others >= MAX_STANDBY) return { kind: "notice", text: `待机的宠物最多 ${MAX_STANDBY} 只。` };
      return { kind: "state", state: "standby" };
    }
    case "rest":
      if (!f.ride && !f.battle && !f.standby) return { kind: "none" };
      return { kind: "state", state: "rest" };
  }
}

/** 休息时骑着的先下来；同时出战的这只下来后还在出战，要再点一次休息 */
export function restNote(p: PetInfo, battleSlot: number, rideSlot: number): string {
  return p.slot === rideSlot && p.slot === battleSlot ? "已下骑，这只仍在出战；再点一次休息才会收回。" : "";
}
