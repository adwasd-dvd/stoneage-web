// 服务端窗口自动关闭（#660）的单元测试：照原版 login.cpp 的两格规则与服务端替人物按按钮后的关闭。
// 运行：node client/test/serverwindow.test.ts
import { drawWideWindow, npcWindowLines, closesWindow, leftWindowSpot, openServerWindow } from "../src/serverwindow.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const at = { floor: 1000, x: 50, y: 60 };
ok(!leftWindowSpot(at, { floor: 1000, x: 50, y: 60 }), "原地不动不关");
ok(!leftWindowSpot(at, { floor: 1000, x: 51, y: 61 }), "斜走一格不关（两个方向都只差 1）");
ok(leftWindowSpot(at, { floor: 1000, x: 52, y: 60 }), "横向差两格就关");
ok(leftWindowSpot(at, { floor: 1000, x: 50, y: 58 }), "纵向差两格就关");
ok(leftWindowSpot(at, { floor: 1001, x: 50, y: 60 }), "换了地图就关");

ok(closesWindow({ id: 7, seq: 3 }, { id: 7, seq: 3 }), "服务端替人物回答了同一个窗口：关闭");
ok(!closesWindow({ id: 7, seq: 4 }, { id: 7, seq: 3 }), "NPC 已经换了下一个窗口：不关");
ok(!closesWindow({ id: 8, seq: 3 }, { id: 7, seq: 3 }), "别的 NPC 的窗口：不关");
ok(!closesWindow(null, { id: 7, seq: 3 }), "没开窗口：什么也不做");

// 当前开着的窗口：商店也要算进来（Codex 审核 #678）
const shopMenu = { id: 9, seq: 280 }, shopBuy = { id: 9, seq: 281 }, talk = { id: 7, seq: 3 }, skill = { id: 5, seq: 400 };
ok(closesWindow(openServerWindow("shop", { shop: shopMenu }), { id: 9, seq: 280 }), "辅助替人物关了商店：画面上的商店关闭");
ok(openServerWindow("shop", { npc: talk, shop: shopBuy }) === shopBuy, "开着商店时比对商店的窗口，不是旧的 NPC 窗口");
ok(openServerWindow("petskill", { petskill: skill }) === skill, "宠物技能店比对它自己的窗口");
ok(openServerWindow("npc", { npc: talk, shop: shopMenu }) === talk, "开着 NPC 对话时比对对话窗口");
ok(openServerWindow("msg", { npc: talk, shop: shopMenu }) === null, "普通提示框不是服务端窗口");
ok(openServerWindow(undefined, { shop: shopMenu }) === null, "没开窗口");
// 迟到的关闭消息：同一家商店已经换成买东西的窗口，旧选单的关闭不能把新窗口关掉
ok(!closesWindow(openServerWindow("shop", { shop: shopBuy }), { id: 9, seq: 280 }), "迟到的关闭（旧 seq）不关同一 NPC 的新窗口");
ok(!closesWindow(openServerWindow("npc", { npc: { id: 7, seq: 4 } }), talk), "迟到的关闭不关 NPC 的下一个对话窗口");
ok(!closesWindow(openServerWindow("shop", { shop: { id: 11, seq: 280 } }), { id: 9, seq: 280 }), "迟到的关闭不关另一家商店的同类窗口");

// 本地翻页不能触发 NPC 的上一页/下一页，更不能提前确认交宠。
const dialog = { page: 0, lines: Array.from({ length: 17 }, (_, i) => "正文" + i), win: { buttons: 4 | 8 | 16 | 32 } };
const shown: string[] = [];
function draw(click = "") {
  shown.length = 0;
  return drawWideWindow({
    window() {},
    text(_x, _y, text, _color, id) { shown.push(text); return id === click; },
  }, dialog);
}
ok(draw("npc-btn2") === 4 && shown.includes("正文16") && !shown.includes("继续看"), "17 行沿用单页确认");
dialog.lines.push(...npcWindowLines("宠".repeat(29 * 16) + "末尾", 58));
ok(draw("npc-btn2") === 0 && shown.includes("正文15") && !shown.includes("正文16"), "首屏只显示 16 行，不能确认");
ok(draw("npc-read-next") === 0 && draw("npc-btn5") === 0 && shown.includes("正文16"), "本地第二页保留上一屏余文，不发送服务器翻页");
ok(draw("npc-read-next") === 0 && draw("npc-btn3") === 8 && shown.includes("末尾"), "全角换行末页显示完整内容并可取消");
ok(draw("npc-read-prev") === 0 && dialog.page === 1 && draw("npc-btn2") === 0, "回看后不能误确认");
ok(draw("npc-read-next") === 0 && draw("npc-btn5") === 32 && draw("npc-btn4") === 16, "末页保留服务器翻页按钮");

if (fail) { console.log(`${fail} 项失败`); process.exit(1); }
console.log("全部通过");
