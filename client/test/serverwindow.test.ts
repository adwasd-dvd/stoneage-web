// 服务端窗口自动关闭（#660）的单元测试：照原版 login.cpp 的两格规则与服务端替人物按按钮后的关闭。
// 运行：node client/test/serverwindow.test.ts
import { closesWindow, leftWindowSpot } from "../src/serverwindow.ts";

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

if (fail) { console.log(`${fail} 项失败`); process.exit(1); }
console.log("全部通过");
