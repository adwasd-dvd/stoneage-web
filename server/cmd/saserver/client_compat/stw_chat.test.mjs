import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const { FieldAssist, stwSpeechArm, stwSpeechStop, stwSpeechSend, stwTeamReset } =
  await import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));

function make() {
  const sends = [], state = { field: { self: { id: 1 } } };
  const a = new FieldAssist(null, {
    state: () => state,
    sendNearby: (...args) => { sends.push(args); return true; },
  });
  a.key = "login";
  a.chatDraft = { value: "一起出发" };
  a.phrasePicker = { color: { value: "4" } };
  return {a, state, sends};
}

test("146: foreground deadlines, no burst or replay, no implicit color or draft changes", () => {
  const {a, state, sends} = make();
  stwSpeechArm(a,100);
  stwSpeechSend(a,3099,true);
  assert.deepEqual(sends,[]);
  stwSpeechSend(a,3100,true);
  assert.deepEqual(sends,[["一起出发",4]]);
  state.battle = true;
  stwSpeechSend(a,7000,true);
  state.battle = false;
  state.blocked = true;
  stwSpeechSend(a,10000,true);
  state.blocked = false;
  stwSpeechSend(a,10001,true);
  assert.equal(sends.length,1);
  stwSpeechSend(a,100000,true);
  stwSpeechSend(a,100001,true);
  assert.equal(sends.length,2);
  stwSpeechStop(a);
  stwSpeechSend(a,110000,true);
  assert.equal(sends.length,2);
  assert.equal(a.chatDraft.value,"一起出发");
});

test("146: rotation advances on success, only for this character and unchanged text", () => {
  const {a,state,sends} = make();
  stwSpeechArm(a,0);
  a.teamSession.speech.cycle = true;
  for (let i=1;i<=11;i++) stwSpeechSend(a,i*3000,true);
  assert.deepEqual(sends.map(s=>s[1]), [0,1,2,3,4,5,6,7,8,9,0]);
  a.chatDraft.value = "另一条";
  stwSpeechSend(a,36000,true);
  assert.equal(a.teamSession.speech.job,null);
  stwSpeechArm(a,37000);
  state.field.self.id++;
  stwSpeechSend(a,40000,true);
  assert.equal(a.teamSession.speech.job,null);
  stwSpeechArm(a,41000);
  stwTeamReset(a);
  stwSpeechSend(a,50000,true);
  assert.equal(sends.length,11);
});

test("146: reject empty text, commands, multiline, disabled assist and missing character", () => {
  const {a,sends} = make();
  for (const text of ["  ","  /npc 你好","第一行\n第二行","a".repeat(121)]) {
    a.chatDraft.value = text;
    stwSpeechArm(a,0);
    stwSpeechSend(a,3000,true);
    stwSpeechSend(a,4000);
  }
  a.chatDraft.value = "问候";
  a.requested = false;
  stwSpeechArm(a,0);
  stwSpeechSend(a,5000);
  a.requested = true;
  a.key = "";
  stwSpeechSend(a,6000);
  assert.deepEqual(sends,[]);
});

test("188: quiz requires consent, hands off to existing tasks, one answer per window", () => {
  const {a} = make();
  const m = {t:"NpcWindow", id:7, seq:285, kind:"select", buttons:2,
    text:"4\n   quiz 第 1 题\n石器时代的世界的名称是?\n \n\n１． 尼结\n２． 尼斯\n３． 眯斯"};
  a.quizEnabled = {checked:false};
  a.quizNote = {};
  assert.equal(a.quizReply(m),null);
  a.quizEnabled.checked = true;
  a.serverTask = {state:"running"};
  assert.equal(a.quizReply(m),null);
  a.serverTask = null;
  assert.deepEqual(a.quizReply(m),{button:0,selection:"2"});
  assert.equal(a.quizReply({...m}),null);
  assert.equal(a.quizReply({...m,seq:284}),null);
  assert.deepEqual(a.quizReply(m),{button:0,selection:"2"});
});
