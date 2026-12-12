// 服务端窗口（NPC 对话、商店、宠物技能店）什么时候自己关掉，照原版客户端（#660）：
// - 打开时记下人物所在格（login.cpp openServerWindow：wnOpenX = nowGx; wnOpenY = nowGy）；
// - 人物离开那格两格以上就关掉，不回传（login.cpp：ABS(wnOpenX - nowGx) >= 2 || ABS(wnOpenY - nowGy) >= 2 时 wnCloseFlag = 1，
//   各窗口见到 wnCloseFlag 就把 id 设成 100 关闭，100 不在按钮范围里所以不送 WN）；
// - 回到地图画面（战斗结束、重新登录）时清掉窗口（process.cpp 进入地图时 initOpenServerWindow：windowTypeWN = -1）；
// - 服务端替人物按了按钮（辅助脚本、托管）时送 kind "close"，等于原版点了按钮后窗口关闭。

export type WindowSpot = { floor: number; x: number; y: number };

/** 人物是否已经离开窗口打开时的位置（换了地图，或任一方向差两格以上）。 */
export function leftWindowSpot(at: WindowSpot, now: WindowSpot): boolean {
  return now.floor !== at.floor || Math.abs(now.x - at.x) >= 2 || Math.abs(now.y - at.y) >= 2;
}

/** 服务端说某个窗口已经替人物回答了：只关同一个 NPC 的同一个窗口。 */
export function closesWindow(open: { id: number; seq: number } | null, close: { id: number; seq: number }): boolean {
  return !!open && open.id === close.id && open.seq === close.seq;
}

type WindowRef = { id: number; seq: number } | null | undefined;

/**
 * 画面上开着的服务端窗口：NPC 对话、商店、宠物技能店各自保存窗口，
 * 关闭消息要跟当前开着的那一个比 id 与 seq（#660：商店也算）。
 */
export function openServerWindow(kind: string | null | undefined, wins: { npc?: WindowRef; shop?: WindowRef; petskill?: WindowRef }): { id: number; seq: number } | null {
  if (kind === "npc") return wins.npc ?? null;
  if (kind === "shop") return wins.shop ?? null;
  if (kind === "petskill") return wins.petskill ?? null;
  return null;
}
