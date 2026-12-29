import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

const main = readFileSync(0, "utf8");
const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
const subscribe = main.indexOf('c.on("BattleStart"');
const nextSubscription = main.indexOf('c.on("BattleTurn"', subscribe);
assert.ok(subscribe >= 0 && nextSubscription > subscribe, "built main must have the battle listener");

for (const powered of [true, false]) for (const quick of [false, true]) {
  let startBattle;
  const c = { on(type, fn) { assert.equal(type, "BattleStart"); startBattle = fn; } };
  class FieldScreen {}
  class TestBattleScreen {
    constructor(host, packet) { this.host = host; this.packet = packet; }
  }
  const fieldScreen = new FieldScreen();
  const env = {
    c, FieldScreen, BattleScreen: TestBattleScreen,
    screen: quick ? fieldScreen : { name: "battle animation in progress" },
    field: { floor: 300, target: {} },
    settings: { autoBattle: !quick, quickBattle: quick },
    audio: { se() {}, ambientFrame() {}, playBgm() {} },
    battleBgm() {},
    app: { go(screen) { env.screen = screen; } },
    assist: { powered, battleStarted() {} },
    ui: {}, assets: {}, ASSETS: "", chat() {},
    closeServerWindow() {}, // #660: a fight closes any open server window
  };

  let finishes = 0;
  const originalBattle = {
    finishIfEnded: BattleScreen.prototype.finishIfEnded,
    host: {
      finish(end) {
        assert.equal(end.result, "win");
        finishes++;
        env.battle = null;
        env.screen = fieldScreen;
      },
    },
  };
  env.battle = originalBattle;
  new Function("env", `with (env) { ${main.slice(subscribe, nextSubscription)} }`)(env);

  const packet = { mySlot: 0, fighters: [{ slot: 0 }, { slot: 1 }, { slot: 10 }] };
  startBattle(packet);
  assert.equal(finishes, 0);
  assert.equal(env.battle, originalBattle, "an active fight must survive a duplicate start");

  originalBattle.end = { result: "win" };
  startBattle(packet);
  assert.equal(finishes, 1);
  assert.equal(env.battle.packet, packet, "the whole party must receive the next fight before its first turn");
  assert.equal(env.battle.host.quick(), powered && quick);
  assert.equal(env.battle.host.auto(), powered);
}

// The old positions may still be visible to participants who haven't played
// the departure animation. Joining with no pet must retire the old pet.
const existing = { fighters: new Map([[2, { old: true }], [7, { old: true }], [8, { other: true }]]), coming: new Map(), queue: [] };
BattleScreen.prototype.join.call(existing, { fighters: [{ slot: 2, name: "rescuer" }] });
assert.equal(existing.fighters.get(2).f.name, "rescuer");
assert.equal(existing.fighters.has(7), false, "a pet from the departed player must not remain");
assert.equal(existing.fighters.get(8).other, true);
BattleScreen.prototype.join.call(existing, { fighters: [{ slot: 2, name: "second rescuer" }, { slot: 7, name: "new pet" }] });
assert.equal(existing.fighters.get(7).f.name, "new pet");
