import assert from "node:assert/strict";
import { DUTY, FamilyWindow, type FamilyHost } from "../src/family.ts";
import { Ui } from "../src/ui.ts";

// 只替换字体测量和底图，点击按 Ui 上一帧的实际热区判定。
Object.assign(globalThis, { location: { search: "" }, document: { createElement: () => ({
  getContext: () => ({ measureText: (s: string) => ({ width: s.length * 14 }) }),
}) } });
const mouse = { x: 0, y: 0, clicked: false };
const ui = new Ui({ tile: () => undefined } as any, mouse as any);
const sent: string[] = [];
const fm = new FamilyWindow({ ui, send: (s: string) => sent.push(s) } as FamilyHost);
fm.status.index = 1;
function frame() {
  ui.begin();
  fm.frame([], false);
  ui.end();
}
function click(label: string) {
  frame();
  const t = ui.texts.find(t => t.text.trim() === label);
  assert.ok(t, label);
  Object.assign(mouse, { x: t.x + 12, y: t.y + 6, clicked: true });
  frame();
}
for (const duty of [DUTY.LEADER, DUTY.ELDER]) {
  fm.status.duty = duty;
  fm.toggle();
  click("族长功能");
  click("制作骑乘证明");
  assert.equal(sent.pop(), "L|L|2");
  fm.toggle();
  click("族长功能");
  click("家族成员列表");
  assert.equal(sent.pop(), "L|F|1");
  const text = "0|甲|30|1|0|1|3|1|0\n7|乙|10|1|0|0|2|1|0" + "\n".repeat(9) + "是否继续召募家族人员|0|1\n";
  assert.ok(fm.onWindow({ t: "NpcWindow", kind: "fmmembers", id: 0, seq: 375, buttons: 1, text }));
  frame();
  assert.ok(ui.texts.some(t => t.text === "乙"));
  click("[审核加入]");
  frame();
  assert.ok(!ui.texts.some(t => t.text === "等级"), "弹窗不叠画列表文字");
  click("批准加入");
  assert.equal(sent.pop(), "M|乙|7|1");
}
