import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
const { stwQuizAnswer } = await import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));

const quiz = { t: "NpcWindow", id: 7, seq: 285 };
const choose = {
  ...quiz, kind: "select", buttons: 2,
  text: "4\n   quiz 第 1 题\n石器时代的世界的名称是?\n \n\n１． 尼结\n２． 尼斯\n３． 眯斯",
};
const fill = {
  ...quiz, kind: "input", buttons: 1,
  text: "   quiz 第 2 题\n到卡鲁它那上学的小孩子有几个人？（半形数字）\n\n \n↓写在这里\n※(写完请按ＯＫ)",
};

test("STW quiz follows current two- and three-way option order, not a remembered slot", () => {
  for (const [i, options] of [
    ["尼斯", "尼结", "眯斯"], ["尼结", "尼斯", "眯斯"], ["尼结", "眯斯", "尼斯"],
  ].entries()) {
    const text = choose.text.split("１．")[0] + options.map((s, j) => "１２３"[j] + "． " + s).join("\n");
    assert.deepEqual(stwQuizAnswer({...choose, text}), {button: 0, selection: String(i + 1)});
  }
  const text = "4\n   quiz 第 12 题\n近藏的宠物的名字是？\n \n\n１． 小胜\n２． 小卡";
  assert.deepEqual(stwQuizAnswer({...choose, text}), {button: 0, selection: "2"});
  assert.equal(stwQuizAnswer({...choose, text: text.replace("小卡", "小卡片")}), null);
  assert.equal(stwQuizAnswer({...choose, text: text.replace("小胜", "小卡")}), null);
});

test("STW quiz trims padding, retains punctuation and sends the original full written answer", () => {
  assert.deepEqual(stwQuizAnswer(fill), {button: 1, selection: "5人"});
  const text = "   quiz 第 1 题\n 晒干的海星跟晒干的炭可以做成哪种料理？\n\n\n \n↓写在这里\n※(写完请按ＯＫ)";
  assert.deepEqual(stwQuizAnswer({...fill, text}), {button: 1, selection: "海星火焰"});
  assert.equal(stwQuizAnswer({...fill, text: text.replace("？", "！")}), null);
  const long = "5\n   quiz 第 3 题\n乌西摩尼叶的说明中，‘解毒的？？？植物’这个‘？？？’要放入什么？   \n\n１． 羊齿类\n２． 热带性\n３． 全红的";
  assert.deepEqual(stwQuizAnswer({...choose, text: long}), {button: 0, selection: "2"});
});

test("STW quiz conflicting answers require one uniquely matching visible option", () => {
  const title = "下列哪种料理没有回复气力22的效果?";
  const text = "4\n   quiz 第 1 题\n" + title + "\n \n\n１． 香料沙拉\n２． 石烤地瓜\n３． 烂青菜的串烧";
  assert.deepEqual(stwQuizAnswer({...choose, text}), {button: 0, selection: "2"});
  assert.equal(stwQuizAnswer({...choose, text: text.replace("香料沙拉", "石烤芋头")}), null);
  assert.equal(stwQuizAnswer({...fill, text: "   quiz 第 2 题\n" + title + "\n\n\n \n↓写在这里\n※(写完请按ＯＫ)"}), null);
});

test("STW quiz ignores entry prompts, other windows, absent answers and malformed messages", () => {
  assert.equal(stwQuizAnswer(null), null);
  for (const change of [
    {seq: 284}, {seq: 286}, {id: 0}, {id: -4}, {id: 1.5}, {t: "NpcTalk"}, {kind: "message"},
    {kind: "input", buttons: 1}, {kind: "close"}, {buttons: 3}, {text: null},
    {text: choose.text.replace("世界", "另一个世界")}, {text: choose.text.replace("第 1", "第 0")},
    {text: choose.text.replace("２．", "３．")}, {text: choose.text.replace("眯斯", "")},
    {text: choose.text.replace("4\n", "0\n")}, {text: choose.text + "\n确认付费"},
  ]) assert.equal(stwQuizAnswer({...choose, ...change}), null);
  for (const change of [{seq: 284}, {buttons: 2}, {kind: "wideinput"}, {text: fill.text + "\n"}, {text: fill.text.replace("ＯＫ", "取消")}])
    assert.equal(stwQuizAnswer({...fill, ...change}), null);
});
