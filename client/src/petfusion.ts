// 宠物融合（#584）的客户端纯逻辑：选宠物窗口（WINDOWS_MESSAGETYPE_PETFUSION）的点选与回传、宠物蛋的状态文字。
// 画面在 petshop.ts（drawPetFusion）与 pets.ts（宠物窗口）；这里不碰画面，方便测试。

import type { PetEgg, PetInfo } from "./proto.gen.ts";

export const FUSION_ROLES = ["主宠", "副宠1", "副宠2"];

/** 不能拿来融合的（宠物蛋、融合宠、寄宠物邮件中、骑乘中）：选不了；其余的资格由服务端检查 */
export function fusionBlocked(p: PetInfo): string {
  if (p.egg) return "宠物蛋";
  if (p.fused) return "融合宠";
  if (p.state === "mail") return "邮件中";
  if (p.state === "ride") return "骑乘中";
  return "";
}

/** 点一只宠物：已选的取消（后面的往前补），没选的依序当主宠、副宠1、副宠2；picks 是宠物栏编号（从 0 起） */
export function togglePick(picks: number[], slot: number): number[] {
  if (picks.includes(slot)) return picks.filter((s) => s !== slot);
  if (picks.length >= FUSION_ROLES.length) return picks;
  return [...picks, slot];
}

/** 回传 "主宠|副宠1|副宠2"（从 1 起，副宠2 没选是 0）；不到两只回传 null */
export function fusionReply(picks: number[]): string | null {
  if (picks.length < 2) return null;
  return [picks[0] + 1, picks[1] + 1, picks.length > 2 ? picks[2] + 1 : 0].join("|");
}

// 收到 Pets 消息的时间：wait 是“送出时还要等几秒”，倒数从收包算起（不是第一次打开窗口时）
const eggReceived = new WeakMap<PetEgg, number>();

/** 收到 Pets 消息时呼叫：记下每个蛋状态的收包时间（新消息的蛋是新物件，重新计时） */
export function noteEggs(pets: PetInfo[], now: number) {
  for (const p of pets) if (p.egg && !eggReceived.has(p.egg)) eggReceived.set(p.egg, now);
}

/** 收包以来过了多少毫秒（没记到的当作刚收到） */
export function eggElapsed(egg: PetEgg, now: number): number {
  const t = eggReceived.get(egg);
  if (t === undefined) { eggReceived.set(egg, now); return 0; }
  return now - t;
}

/** 宠物蛋状态：还要喂几次、多久后能喂（wait 是服务端送来时还要等的秒数，elapsedMs 是之后过了多久）与营养值。
 *  选填的 egg 不经过 fillDefaults，Go 也会省略 0（wait、feeds），缺的一律当 0。 */
export function eggLines(egg: PetEgg, elapsedMs: number): { text: string; ready: boolean }[] {
  const wait = Number(egg.wait) || 0, feeds = Number(egg.feeds) || 0;
  const left = Math.max(0, wait - Math.floor(elapsedMs / 1000));
  const out = [{ text: `宠物蛋：还要喂食 ${feeds} 次`, ready: false }];
  if (left <= 0) out.push({ text: "现在可以喂食营养剂", ready: true });
  else out.push({ text: `${Math.floor(left / 60)}分${left % 60}秒后可以喂食`, ready: false });
  const n = egg.nutrient ?? [];
  out.push({ text: `营养 体${n[0] ?? 0} 腕${n[1] ?? 0} 耐${n[2] ?? 0} 敏${n[3] ?? 0}`, ready: false });
  out.push({ text: "上线时才计时；超过 2.5 小时没喂品质会变差", ready: false });
  return out;
}
