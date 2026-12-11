// 名字颜色（#643）的单元测试：服务端送的 nameColor 是原版 FONT_PAL 下标（按转生次数），客户端换成 loadrealbin.h FontPal 的颜色。
// 运行：node client/test/namecolor.test.ts
import { FONT, FONT_PAL, nameColorOf } from "../src/ui.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

// 服务端 transNameColor 的输出：0 转 0、1 转 4、2 转 5、3 转 1、4 转 6、5 转 2、6 转 8
const byTrans: [number, number, string][] = [
  [0, 0, "#ffffff"], [1, 4, "#ffea39"], [2, 5, "#a0f43a"], [3, 1, "#00ffff"], [4, 6, "#b53817"], [5, 2, "#ff00ff"], [6, 8, "#a6caf0"],
];
for (const [trans, index, rgb] of byTrans) ok(nameColorOf(index) === rgb, `${trans} 转（下标 ${index}）是 ${rgb}`);
ok(nameColorOf(undefined) === FONT.WHITE, "没送 nameColor（NPC、0 转省略）是白色");
ok(nameColorOf(99) === FONT.WHITE, "超出调色范围是白色");
ok(FONT_PAL.length === 10 && FONT_PAL[7] === FONT.GRAY && FONT_PAL[9] === FONT.GREEN2, "FONT_PAL 是原版 0..9 的顺序");

if (fail) { console.log(`${fail} 项失败`); process.exit(1); }
console.log("全部通过");
