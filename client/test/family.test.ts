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
  const rects: [number, number, number, number][] = [];
  fm.frame(rects, false);
  ui.end();
  return rects;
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
  const [list] = frame();
  assert.ok(list);
  assert.ok(ui.texts.some(t => t.text === "乙"));
  click("[审核加入]");
  Object.assign(mouse, { x: list[0] + 20, y: list[1] + 20 });
  frame();
  assert.ok(ui.overUi(), "职务弹窗拦截原列表区域的地图点击");
  assert.ok(!ui.texts.some(t => t.text === "等级"), "弹窗不叠画列表文字");
  click("拒绝申请");
  Object.assign(mouse, { x: list[0] + 20, y: list[1] + 20 });
  frame();
  assert.ok(ui.overUi(), "拒绝确认也拦截原列表区域的地图点击");
  click("取  消");
  assert.equal(sent.length, 0);
  click("[审核加入]");
  click("批准加入");
  assert.equal(sent.pop(), "M|乙|7|1");
}

for (const schedule of ["无挑战排程", "1/2 20:00【石器时代二线】\n乙乙乙乙乙乙乙乙 ｖｓ 甲甲甲甲甲甲甲甲"]) {
  fm.toggle();
  click("家族资料");
  assert.equal(sent.pop(), "S|D2");
  const text = `甲甲甲甲甲甲甲甲|8|甲族长|1|100|80|3|0|${schedule}|123|45|0`;
  assert.ok(fm.onWindow({ t: "NpcWindow", kind: "fmdetail", id: 0, seq: 0, buttons: 1, text }));
  const [box] = frame();
  const rows = schedule.split("\n");
  for (const label of [...rows, "家族气势：123", "个人气势：45"]) {
    const t = ui.texts.find(t => t.text === label);
    assert.ok(t, label);
    assert.ok(t.x >= box[0] && t.x + 14 * label.length <= box[2] && t.y + 16 < box[3]);
    if (rows.length > 1 && rows.includes(label)) {
      assert.ok(ui.texts.every(other => other === t || Math.abs(other.y - t.y) >= 16));
    }
  }
  click("离  开");
  assert.deepEqual(frame(), []);
}
