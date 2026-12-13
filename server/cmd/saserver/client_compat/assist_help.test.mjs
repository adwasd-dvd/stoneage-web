import assert from "node:assert/strict";
import { test } from "node:test";

const { ScriptHelp } = await import(process.env.STONEAGE_ASSIST_MODULES
  ? new URL("assist_help.js", `file://${process.env.STONEAGE_ASSIST_MODULES}/`)
  : "./assist_help.js");

test("script help requests a preview and confirms only the current pause", () => {
  const originalDocument = globalThis.document;
  const node = () => ({ appendChild: (child) => child, setAttribute() {} });
  globalThis.document = { createElement: node };
  try {
    const sent = [];
    const help = new ScriptHelp(node(), (command) => sent.push(command));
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
  } finally {
    globalThis.document = originalDocument;
  }
});
