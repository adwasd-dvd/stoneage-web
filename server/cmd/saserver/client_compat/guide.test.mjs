import assert from "node:assert/strict";
import { join } from "node:path";
import { test } from "node:test";
import { pathToFileURL } from "node:url";

const { gameGuideRows, filterGameGuide, attachGameGuide } =
  await import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));
const url = "/guide/v1/catalog.json";
const doc = await (await fetch(process.env.STONEAGE_GUIDE_URL + url)).json();

test("shared journey guides explain the steps without arming a script", () => {
  const rows = gameGuideRows(doc);
  const find = q => filterGameGuide(rows, q);
  assert.match(find("吉鲁岛五连")[0].text, /五兄弟.*3000/);
  assert.equal(find("吉鲁岛五连")[0].script, null);
  assert.match(find("北岛十连")[0].text, /三龙/);
  assert.match(find("北岛六连")[0].text, /萨顿/);
  assert.match(find("南岛七连")[0].text, /护身符.*龙洞/);
  assert.match(find("南岛八连")[0].text, /伐木.*牧场/);
  assert.match(find("恐龙博士")[0].text, /贝鲁卡/);
  assert.equal(gameGuideRows({ ...doc, journeys: undefined }).length, rows.length - 6);
});

test("public snapshot, exact numbers and branch ambiguity", () => {
  const rows = gameGuideRows(doc);
  const find = q => filterGameGuide(rows, q);
  assert.equal(find("#2607").length, 4);
  assert.match(find("卡坦捉鱼 邦恩吉")[0].text, /174,781/);
  assert.equal(gameGuideRows({ ...doc, katan: undefined }).length, rows.length - 4);
  assert.deepEqual(find("＃２５６１").map(r => r.script), ["quest:jot-a", "quest:jot-b"]);
  assert.deepEqual(find("#2587").map(r => r.script), ["quest:sot-C-13", "quest:sot-D-13"]);
  assert.equal(find("#256").length, 0);
  assert.equal(find("#2517").length, 5);
  assert.equal(find("五兄弟 利则诺顿")[0].script, "quest:five-brothers");
  assert.equal(find("双子草")[0].script, "katan-well-merchant");
  assert.match(find("#13062")[0].text, /2000/);
  assert.match(find("宠物仓库")[0].text, /加 20/);
  assert.equal(find("未收录的随机名字").length, 0);
  assert.throws(() => gameGuideRows({ ...doc, schema: "stoneage.guide.v2" }));
  assert.throws(() => gameGuideRows({ ...doc, jot: null }));
  assert.throws(() => gameGuideRows({ ...doc, jot: [] }));
  assert.throws(() => gameGuideRows({ ...doc, jot: [{ ...doc.jot[1], flowerDone: true }] }));
});

test("guide loads on demand, retries, and only selects a current entry", async t => {
  class El {
    children = [];
    setAttribute(key, value) { this[key] = value; }
    append(el) { this.children.push(el); }
    replaceChildren() { this.children = []; }
  }
  const root = new El(), visits = [];
  const original = globalThis.document;
  t.after(() => { globalThis.document = original; });
  globalThis.document = { createElement: tag => new El() };
  let requests = 0;
  t.mock.method(globalThis, "fetch", async (path, options) => {
    assert.equal(path, url);
    assert.equal(options.credentials, "omit");
    if (++requests === 1) throw new Error("offline");
    return { ok: true, json: async () => doc };
  });
  const assist = { catalog: [{ id: "quest:jot-b" }], selectCatalogScript(id) { visits.push(id); return true; }, catalogSelect: { focus() {} } };
  const guide = attachGameGuide(root, assist);
  const panel = root.children[0];
  const [,input,status,list] = panel.children;
  assert.equal(requests, 0);
  panel.open = true;
  await panel.ontoggle();
  assert.match(status.textContent, /重试/);
  await panel.ontoggle();
  input.value = "#2561";
  input.oninput({ stopPropagation() {} });
  assert.equal(requests, 2);
  assert.equal(list.children.length, 2);
  assert.equal(list.children[0].children.length, 2);
  const button = list.children[1].children[2];
  assert.equal(button.type, "button");
  let blocked = false;
  input.onkeydown({ key: "Enter", preventDefault() { blocked = true; } });
  assert.ok(blocked);
  assist.catalog = [];
  button.onclick();
  assert.deepEqual(visits, []);
  assist.catalog = [{ id: "quest:jot-b" }];
  guide.refresh();
  list.children[1].children[2].onclick();
  assert.deepEqual(visits, ["quest:jot-b"]);
  assert.equal(panel.open, false);
  guide.clear();
  assert.equal(input.value, "");
  assert.equal(list.children.length, 0);
});

test("compare growth by exact reference name, never arm a script or infer a location", () => {
  const rows = gameGuideRows(doc);
  assert.equal(doc.growth.length, 153);
  assert.equal(gameGuideRows({ ...doc, growth: undefined }).length, rows.length - 153);
  for (const r of doc.growth) {
    assert.deepEqual(Object.keys(r).sort(), ["pet","referenceAttackGrowth","referenceDefenseGrowth","referenceHpGrowth","referenceSpeedGrowth"]);
    assert.equal(filterGameGuide(rows, r.pet + "成长")[0].title, "宠物成长 · " + r.pet);
  }
  const pair = filterGameGuide(rows, "乌力斯坦 和 乌力乌力 成长");
  assert.equal(pair.length, 2);
  assert.deepEqual(filterGameGuide(rows, "乌力斯坦和乌力乌力成长？"), pair);
  assert.deepEqual(filterGameGuide(rows, "乌力斯坦和乌力斯坦成长！"), [pair[0]]);
  assert.ok(pair.every(r => !r.script && !r.items.length));
  assert.match(pair[0].text, /体力 9.7，攻击 1.573，防御 1.625，敏捷 1.042/);
  assert.equal(filterGameGuide(rows, "乌力斯坦和未知成长").length, 0);
  assert.throws(() => gameGuideRows({ ...doc, growth: [{pet:"乌力乌力"}] }));
});

test("album names and printed references resolve to the same growth row", () => {
  const rows = gameGuideRows(doc);
  const older = gameGuideRows({ ...doc, growthAliases: undefined });
  assert.equal(doc.growthAliases.length, 4);
  for (const {pet, albumName, albumNumber} of doc.growthAliases) {
    const [original] = filterGameGuide(rows, pet + "成长");
    assert.ok(original.text.includes("图鉴第 " + albumNumber + " 号「" + albumName + "」"));
    assert.deepEqual(filterGameGuide(rows, albumName + "成长"), [original]);
    assert.deepEqual(filterGameGuide(rows, albumName + "和" + pet + "成长"), [original]);
    assert.equal(filterGameGuide(older, pet + "成长").length, 1);
    assert.equal(filterGameGuide(older, albumName + "成长").length, 0);
  }
  assert.equal(filterGameGuide(rows, "布依伦斯和拉可洛斯成长").length, 2);
  assert.equal(filterGameGuide(rows, "风魔兽成长").length, 0);
  assert.equal(filterGameGuide(rows, "#187").length, 0);
});

test("cave battles show destinations and tolerate an older snapshot", () => {
  const rows = gameGuideRows(doc);
  assert.equal(gameGuideRows({ ...doc, darkCave: undefined }).length, rows.length - 2);
  const find = q => filterGameGuide(rows, q);
  assert.deepEqual(find("MM 转宠").map(r => r.script), ["quest:dark-cave-maze", "quest:dark-cave-upper"]);
  assert.deepEqual(find("玛蕾菲雅宠物转生"), find("MM 转宠"));
  assert.deepEqual(find("ＭＭ转宠？"), find("MM 转宠"));
  assert.match(find("漆黑的守护兽")[0].text, /5 名敌人，最高 110 级.*32011（56,36）/);
  assert.match(find("帖拉所伊朵 32020")[0].text, /10 名敌人，最高 120 级.*32021（29,57）/);
  assert.equal(find("#32020").length, 0);
  assert.throws(() => gameGuideRows({ ...doc, darkCave: [{ ...doc.darkCave[0], enemies: [] }] }));
});

test("MM lookups distinguish generations, current cap and alternate landing", () => {
  const rows = gameGuideRows(doc);
  const find = q => filterGameGuide(rows, q);
  assert.equal(gameGuideRows({ ...doc, marefia: undefined }).length, rows.length - doc.marefia.length);
  assert.deepEqual(find("一代 MM 15级").map(r => r.marefia.floor), [1400]);
  if (doc.marefia.some(r => r.generation === 1 && r.level === 20)) {
    assert.match(find("一代MM20")[0].text, /49,26.*10103.*43,43.*25 级/);
    assert.ok(find("二代MM20").every(r => !r.text.includes("10103")));
  }
  for (const level of [30, 35]) {
    const [row] = find(`一代MM${level}`);
    if (!row) continue; // Partial catalog fixtures may omit these levels.
    assert.deepEqual(row.marefia.practice, {soloItem:13061, returnSoloItem:13063, floor:10103, x:43, y:43});
    assert.match(row.text, /10103.*2609.*2704.*13061.*13063/);
  }
  const [ford] = find("一代MM40");
  if (ford) {
    assert.deepEqual(ford.marefia.practice, {soloItem:13065, returnSoloItem:13066, floor:30104, x:20, y:40});
    assert.match(ford.text, /30104.*65 级.*成人礼/);
    // The shopping advice may mention the return ticket before the outbound one.
    assert.match(ford.text, /福村单人羽毛（13065）[^。]*到福村补给/);
    assert.match(ford.text, /奇喀喀单人羽毛（13066）[^。]*留到 45 级再用/);
  }
  for (const [level, item, expected] of [[45,13063,/30104.*50 级.*20105.*13063/], [50,13065,/30104.*55 级.*6000.*两枚/]]) {
    const [row] = find(`一代MM${level}`);
    if (!row) continue;
    assert.deepEqual(row.marefia.practice, {soloItem:13065, returnSoloItem:item, floor:30104, x:20, y:40});
    assert.match(row.text, expected);
  }
  const first = find("一代MM15")[0];
  assert.match(first.text, /13061.*2609.*愿藏桥.*365,440/);
  assert.equal(doc.travel.find(t => t.itemId === first.marefia.practice.soloItem).destination, 1000);
  assert.deepEqual(first.marefia.practice, {soloItem:13061, floor:100, x:365, y:440});
  assert.ok(doc.marefia.filter(r => r.generation === 2).every(r => !r.practice && !r.action.includes("13061")));
  assert.deepEqual(find("二代ＭＭ２５级看风景").map(r => r.marefia.floor), [5577, 5578]);
  assert.deepEqual(find("玛蕾菲雅二代25").map(r => r.marefia.floor), [5577, 5578]);
  assert.match(find("二代MM25")[1].text, /上限未变/);
  assert.equal(find("MM79").length, 0);
  assert.ok(find("MM看风景").every(r => !r.script && r.text.includes("主人")));
  assert.equal(find("MM看风景").length, doc.marefia.length);
  const older = gameGuideRows({ ...doc, marefia: undefined });
  assert.equal(filterGameGuide(older, "MM").length, 2);
  assert.equal(find("MM").length, doc.marefia.length + 2);
  assert.throws(() => gameGuideRows({ ...doc, marefia: [{ ...doc.marefia[0], floor: -1 }] }));
});

test("Ford tickets distinguish departure shops and share a landing", () => {
  const rows = gameGuideRows(doc);
  const find = q => filterGameGuide(rows, q);
  assert.deepEqual(find("福尔德羽毛在哪买？").map(r => r.items[0]), [13045, 13065]);
  assert.deepEqual(find("福村全体羽毛"), find("#13045"));
  assert.deepEqual(find("福尔德村单体羽毛"), find("#13065"));
  assert.match(find("#13045")[0].text, /渔村地图 2000.*7500.*5000（45,53）/);
  assert.match(find("#13065")[0].text, /福尔德村内地图 5001.*2000.*5000（45,53）/);
});

test("material search keeps personal data out of the public route", () => {
  const row = {name:"千年花", itemID:11899, floor:300, x:155, y:229, map:"吉鲁岛", enemy:"恩摩摩", route:"s2-a242bb33ab36"};
  if (doc.drops) {
    assert.deepEqual(doc.drops.find(r => r.itemID === 11899), row);
    assert.ok(doc.drops.every(r => !("stored" in r || "assignedGatheringScript" in r || "recentRepeatedLocalDrop" in r)));
  }
  const rows = gameGuideRows({...doc,drops:[row]});
  assert.equal(filterGameGuide(rows,"千年花在哪里打？")[0].script,row.route);
  assert.match(filterGameGuide(rows,"#11899")[0].text,/恩摩摩/);
});

test("MM stones show hunting sites without promising a ride or a guaranteed roll", () => {
  const rows = gameGuideRows(doc);
  const find = q => filterGameGuide(rows, q);
  assert.deepEqual(find("ＭＭ满石？").map(r => r.stone.floor), [21001,21201,30001,11201]);
  assert.match(find("风灵石")[0].text,/卡坦.*70 级.*成人礼.*单人.*278,325.*11201/);
  assert.equal(find("一代 MM 灵石哪里打").length,4);
  assert.equal(find("二代玛蕾菲雅吃石").length,4);
  assert.equal(find("#19627？")[0],find("火灵石")[0]);
  assert.equal(find("灵石哪里打？").length,4);
  assert.match(find("水灵石")[0].text, /67,62.*13062.*2000 石币.*回村.*手动镶嵌/);
  assert.equal(find("火灵石哪里打")[0], find("#19631")[0]);
  assert.match(find("#19627")[0].text, /30001.*红人龙.*攻击.*19624.*15%.*祖母.*1\/9/);
  assert.deepEqual(find("满石").map(r => r.script), ["mm-stone-earth","mm-stone-water","mm-stone-fire","mm-stone-wind"]);
  const legacy = gameGuideRows({...doc, stones:doc.stones.map(({script,...rest}) => rest)});
  assert.ok(filterGameGuide(legacy,"满石").every(r => !r.script));
  assert.equal(gameGuideRows({...doc, stones:undefined}).length,rows.length-4);
  assert.throws(() => gameGuideRows({...doc, stones:[{...doc.stones[0],floor:0}]}));
});

test("training guide links transport stages and excludes the finished tier", () => {
  const rows = gameGuideRows(doc);
  const find = q => filterGameGuide(rows, q).map(r => r.script);
  assert.deepEqual(find("49级去哪练级"), ["fishing-training-140","fishing-training-zone-478"]);
  assert.deepEqual(find("139级练级"), ["fishing-training-140","fishing-training-zone-880"]);
  assert.deepEqual(find("140级练级"), []);
  assert.match(filterGameGuide(rows, "70级练级")[1].text, /成人礼/);
  assert.equal(gameGuideRows({...doc, training: undefined}).some(r => r.training), false);
});

test("joint training has a separate full course and a stage for the lowest level", () => {
  const rows = gameGuideRows(doc);
  const find = q => filterGameGuide(rows, q).map(r => r.script);
  assert.equal(find("三者同练").length, 18);
  for (const q of ["人宠同练", "练人", "自动加点", "单宠练级", "多宠练级"]) {
    assert.deepEqual(find(q), ["fishing-training-140"]);
  }
  assert.deepEqual(find("1级三者同练"), ["fishing-training-trio-140", "fishing-training-trio-zone-28"]);
  assert.deepEqual(find("125级人宠同练"), ["fishing-training-trio-140", "fishing-training-trio-zone-878"]);
  assert.match(filterGameGuide(rows, "70级人宠同练")[1].text, /成人礼/);
  assert.deepEqual(find("140级人宠同练"), []);
  assert.equal(gameGuideRows({...doc, trioTraining: undefined}).some(r => r.trioTraining), false);
});

test("pet routes follow the lower pet level separately from character training", () => {
  const rows = gameGuideRows(doc);
  const find = q => filterGameGuide(rows, q).map(r => r.script);
  assert.deepEqual(find("练宠"), ["fishing-training-140"]);
  assert.equal(find("双宠练级").length, 18);
  assert.deepEqual(find("1级练宠"), ["fishing-training-pets-140", "fishing-training-pets-zone-28"]);
  assert.deepEqual(find("139级去哪练宠"), ["fishing-training-pets-140", "fishing-training-pets-zone-880"]);
  assert.deepEqual(find("140级练宠"), []);
  assert.match(filterGameGuide(rows, "70级练宠")[1].text, /成人礼/);
  assert.equal(gameGuideRows({...doc, petTraining: undefined}).some(r => r.petTraining), false);
});
