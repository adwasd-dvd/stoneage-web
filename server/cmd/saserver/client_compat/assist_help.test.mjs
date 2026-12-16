import assert from "node:assert/strict";
import { test } from "node:test";

const { ScriptHelp } = await import(process.env.STONEAGE_ASSIST_MODULES
  ? new URL("assist_help.js", `file://${process.env.STONEAGE_ASSIST_MODULES}/`)
  : "./assist_help.js");

function setup(t) {
  const node = () => ({ appendChild: (child) => child, setAttribute() {} });
  const original = Object.getOwnPropertyDescriptor(globalThis, "document");
  globalThis.document = { createElement: node };
  t.after(() => {
    if (original) Object.defineProperty(globalThis, "document", original);
    else delete globalThis.document;
  });
  const sent = [];
  const help = new ScriptHelp(node(), command => sent.push(command));
  return { help, sent };
}

test("script help requests a preview and confirms only the current pause", t => {
  const { help, sent } = setup(t);
  assert.equal(help.group.hidden, true);
  help.show("11");
  help.ask.onclick();
  assert.deepEqual(sent, [{ pauseId: "11" }]);
  assert.equal(help.apply.hidden, true);
  help.report({ pauseId: "10", state: "preview", previewId: "20" });
  assert.equal(help.apply.hidden, true);
  help.report({ pauseId: "11", state: "preview", detail: "补齐后继续", previewId: "20" });
  assert.equal(help.apply.hidden, false);
  help.apply.onclick();
  assert.equal(help.apply.disabled, true);
  assert.deepEqual(sent[1], { pauseId: "11", previewId: "20" });
  help.show("12");
  assert.equal(help.apply.hidden, true);
  assert.equal(help.output.textContent, "");
});

test("timeout and stale quotes allow a fresh diagnosis on the same pause until kept", t => {
  const { help, sent } = setup(t);
  const pauseId = "11";
  help.show(pauseId);
  help.ask.onclick();
  help.report({ pauseId, state: "pending" });
  assert.equal(help.ask.disabled, true);
  assert.equal(help.apply.hidden, true);

  help.report({ pauseId, state: "timeout", detail: "诊断超时，已保留原步骤。" });
  assert.equal(help.output.textContent, "诊断超时，已保留原步骤。");
  assert.equal(help.ask.disabled, false);
  assert.equal(help.apply.hidden, true);
  help.ask.onclick();
  help.report({ pauseId, state: "preview", previewId: "20" });
  assert.equal(help.ask.disabled, true);
  assert.equal(help.apply.hidden, false);
  assert.equal(help.apply.disabled, false);
  help.apply.onclick();

  help.report({ pauseId, state: "stale" });
  assert.equal(help.apply.hidden, true);
  assert.equal(help.apply.disabled, true);
  assert.equal(help.ask.disabled, false);
  help.ask.onclick();
  help.report({ pauseId, state: "kept" });
  assert.equal(help.ask.disabled, true);
  assert.equal(help.apply.hidden, true);
  assert.deepEqual(sent, [{ pauseId }, { pauseId }, { pauseId, previewId: "20" }, { pauseId }]);
});
