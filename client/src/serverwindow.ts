import { FONT, measure, type Ui } from "./ui.ts";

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

export const NPC_BTN = ["确  定", "取  消", "确  定", "取  消", "上一页", "下一页"];
export function npcWindowLines(text: string, maxBytes = 40): string[] {
  // getStrSplit：按换行切开，每行最多 40 个半角宽（全角字算 2）
  const out: string[] = [];
  for (const para of text.split("\n")) {
    let line = "", w = 0;
    for (const ch of para) {
      const cw = ch.charCodeAt(0) > 0xff ? 2 : 1;
      if (w + cw > maxBytes) { out.push(line); line = ""; w = 0; }
      line += ch; w += cw;
    }
    out.push(line);
  }
  return out;
}
const MANOR_X = [0, 104, 344]; // 庄园、家族、时长三列的起点
/**
 * 庄园占据时间表（原版是客户端自己画的 WN 1020）：服务端送的是补好空格的整行，
 * 比例字体下补不齐，这里拆回三列各自定位。庄园名里没有空格，时长只在有主的行尾，
 * 所以家族名里有空格、数字、「已占据」也不会拆错。不是这张表就回 null，照普通文字画。
 */
export function manorRows(win: { id?: number; seq?: number; text?: string }): (string | string[])[] | null {
  const [title, gap, ...rows] = (win.text ?? "").split("\n");
  if (win.id !== 0 || win.seq !== -1 || title.trim() !== "『庄园占据时间表』" || gap || !rows.length) return null;
  const cols = rows.map((r) => /^(\S+庄园)[ 　]+([^]*?)[ 　]*(已占据 -?\d+ 天 -?\d+ 小时)?$/.exec(r)?.slice(1).map((s) => s ?? "") ?? []);
  return cols.every((c) => c.length && measure(c[1]) <= 232) ? [title, "", ...cols] : null;
}
/** WIDEMESSAGE（9×9 格、每行 58 个半角宽，强者表）：文字从上往下，最后一行放按钮 */
export function drawWideWindow(ui: Pick<Ui, "window" | "text">, dialog: { lines: string[]; page: number; win: { buttons: number; id?: number; seq?: number; text?: string } }): number {
  const { page, win } = dialog, lines = manorRows(win) ?? dialog.lines;
  const W = 9, H = 9, len = 58, x = (800 - W * 64) / 2, y = (600 - H * 48) / 2;
  const total = Math.floor((H * 48 - 56) / 20), top = (H * 48 - total * 20) / 2, tx = x + (W * 64 - len * 9) / 2;
  ui.window(x, y, W, H, "npc-win");
  // 超出 17 行时，顶行留给本地阅读导航。末页才显示原有的服务器按钮。
  const multi = lines.length > total - 1;
  const rows = total - (multi ? 2 : 1), pages = Math.max(1, Math.ceil(lines.length / rows));
  if (multi) {
    ui.text(374, y + top, `第 ${page + 1}/${pages} 页`, FONT.AQUA);
    if (page > 0 && ui.text(tx, y + top, "往前看", FONT.YELLOW, "npc-read-prev")) dialog.page--;
    if (page + 1 < pages && ui.text(tx + 460, y + top, "继续看", FONT.YELLOW, "npc-read-next")) dialog.page++;
  }
  lines.slice(page * rows, (page + 1) * rows).forEach((l, i) => {
    [l].flat().forEach((s, k) => { if (s) ui.text(tx + MANOR_X[k], y + top + 20 * (i + Number(multi)), s, FONT.WHITE); });
  });
  if (dialog.page !== page || page + 1 < pages) return 0;
  const bits = [0, 1, 2, 3, 4, 5].filter((i) => win.buttons & (1 << i)).slice(0, 4);
  const bw = W * 64 / (bits.length + 1);
  for (const [k, bit] of bits.entries()) {
    if (ui.text(x + bw * (k + 1) - 27, y + top + 20 * (total - 1) + 8, NPC_BTN[bit], FONT.YELLOW, `npc-btn${bit}`)) return 1 << bit;
  }
  return 0;
}
