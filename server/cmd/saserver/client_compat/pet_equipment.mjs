import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const { ItemWindow } = await import(pathToFileURL(process.argv[2]));
for (const [type, slot] of [[37, 6], [30, 1]]) {
  const calls = [], notices = [];
  let ride = 1;
  const bag = new ItemWindow({
    petList: () => [{ slot: 1 }], ridePet: () => ride,
    petItem: (...args) => calls.push(args), notice: text => notices.push(text),
  });
  bag.toggle();
  const doubleClick = () => { bag.click(9, { type }); bag.click(9, { type }); };
  doubleClick();
  assert.equal(bag.petPage, true);
  assert.deepEqual(calls, []);
  doubleClick();
  assert.deepEqual(notices, ["骑宠不可装装备！"]);
  assert.deepEqual(calls, []);
  ride = -1;
  doubleClick();
  assert.deepEqual(calls, [[1, 9, -1]]);
  bag.click(slot, { type });
  bag.click(10, undefined);
  assert.deepEqual(calls[1], [1, slot, 10]);
}
