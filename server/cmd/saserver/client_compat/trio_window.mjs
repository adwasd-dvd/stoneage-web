import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import vm from 'node:vm';

const main = readFileSync(process.argv[2], 'utf8');
const ui = readFileSync(process.argv[3], 'utf8').replaceAll(/^export /gm, '');
function between(first, next) {
  const start = main.indexOf(first);
  assert.notEqual(start, -1, first);
  const end = main.indexOf(next, start + first.length);
  assert.notEqual(end, -1, next);
  return main.slice(start, end);
}
const dialogs = between('function drawModal() {', 'const app');
const keys = between('const keys = new Set', 'function keyDir()');
const receive = between('    c.on("NpcWindow", (m) => {', '    c.on("ShopWindow"');
assert.ok(main.includes('ui.drawModalLayer(drawModal);'), 'served frame does not draw the NPC modal');

function session(win) {
  const page = new EventTarget(), canvas = new EventTarget(), packets = [];
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, width: 800, height: 600 });
  const frame = vm.runInNewContext(`${ui}
    const mouse = new Mouse(), ui = new Ui({ tile: () => undefined }, mouse);
    mouse.attach(canvas);
    let modal = null;
    const c = { on: (type, fn) => { c[type] = fn; }, send: capture };
    const app = { net: c }, screen = {};
    const shop = { close() {} }, petSkillShop = { close() {} }, familyWnd = () => null;
    class FieldScreen {}
    ${dialogs}
    ${keys}
    ${receive}
    c.NpcWindow(win);
    () => {
      const esc = keyPressed.has('Escape'), click = mouse.clicked;
      ui.begin(); ui.drawModalLayer(drawModal); ui.end(); keyPressed.clear();
      return { esc, click, closed: modal === null, confirm: ui.hits.find(h => h.id === 'npc-btn2') };
    };`, {
    win, capture: p => packets.push({ ...p }), canvas, performance, URLSearchParams, location: { search: '' },
    addEventListener: page.addEventListener.bind(page),
    document: { createElement: () => ({ getContext: () => ({ measureText: s => ({ width: s.length * 14 }) }) }) },
  });
  const { confirm } = frame(); // The actual hit tracker uses the previous frame's button coordinates.
  function event(target, type, props) { target.dispatchEvent(Object.assign(new Event(type), props)); }
  return {
    packets, frame,
    E() { event(page, 'keydown', { key: 'Escape' }); event(page, 'keyup', { key: 'Escape' }); },
    C() {
      assert.ok(confirm, 'the previously drawn Yes button is missing');
      event(canvas, 'mousedown', { button: 0, clientX: (confirm.x1 + confirm.x2) / 2, clientY: (confirm.y1 + confirm.y2) / 2 });
      event(page, 'mouseup', { button: 0 });
    },
  };
}

for (const [name, kind, marked, events, buttons] of [
  ['marked Esc', 'widemessage', true, 'E', [0]],
  ['marked Esc then Yes in one frame', 'widemessage', true, 'EC', [0]],
  ['marked Yes then Esc in one frame', 'widemessage', true, 'CE', [0]],
  ['marked Yes without Esc', 'widemessage', true, 'C', [4]],
  ['ordinary wide Esc', 'widemessage', false, 'E', []],
  ['ordinary wide simultaneous input', 'widemessage', false, 'EC', [4]],
  ['ordinary text Esc', 'message', false, 'E', []],
  ['ordinary select Esc', 'select', false, 'E', [2]],
]) {
  test(name, () => {
    const win = { kind, id: marked ? 0 : 801, seq: 20001, buttons: 12, text: '使用羽毛返回渔村？', ...(marked ? { cancelOnClose: true } : {}) };
    const run = session(win);
    for (const key of events) run[key]();
    const frame = run.frame();
    assert.equal(frame.esc, events.includes('E'));
    assert.equal(frame.click, events.includes('C'));
    assert.equal(frame.closed, true);
    if (events.includes('C')) run.C(); // Clicking the same spot after close must not send again.
    assert.equal(run.frame().closed, true);
    assert.deepEqual(run.packets, buttons.map(button => ({ t: 'NpcWindowReply', id: win.id, seq: win.seq, button, data: '' })));
  });
}
