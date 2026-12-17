import { pathToFileURL } from "node:url";
import assert from "node:assert/strict";
import { fighter, play } from "./battle_play.mjs";

// A zero rideHp is omitted on the wire. It must not inherit the target's
// surviving mount HP when the recoil is played with the two sides reversed.
const attacker = { ...fighter(0), rideHp: 4, rideMaxHp: 50, fallSprite: 100070 };
const target = { ...fighter(10), rideHp: 50, rideMaxHp: 50, fallSprite: 100080 };
const synthetic = [{
  kind: "attack", actor: 0, target: 10, guardian: -1, result: "normal",
  damage: 12, petDamage: 16, hp: 88, rideHp: 34, actorHp: 90,
  recoil: { damage: 10, petDamage: 4, fall: true },
}];
const { Connection } = await import(new URL("./net.js", pathToFileURL(process.argv[2])));
globalThis.WebSocket = class {};
const conn = new Connection("ws://fixture");
let decoded;
conn.on("BattleTurn", turn => { decoded = turn.events; });
conn.ws.onmessage({ data: process.env.NEEDLE_TURN });
conn.ws.onclose({});
assert.equal(decoded[0].recoil.petDamage, 4);
assert.equal(Object.hasOwn(JSON.parse(process.env.NEEDLE_TURN).events[0].recoil, "rideHp"), false);

for (const events of [synthetic, decoded]) {
  const { at, popups, applied } = play(events, [{ ...attacker }, { ...target }]);
  assert.deepEqual(applied.map(e => [e.actor, e.target, e.rideHp]), [[0, 10, 34], [10, 0, 0]]);
  assert.deepEqual([at(0).hp, at(0).rideHp, at(0).f.sprite], [90, 0, 100070]);
  assert.deepEqual([at(10).hp, at(10).rideHp, at(10).f.sprite], [88, 34, 100010]);
  for (const [slot, text] of [[0, "10"], [0, "4"], [10, "12"], [10, "16"]]) {
    assert.equal(popups.filter(p => p.slot === slot && p.text === text).length, 1,
      `expected one ${text} damage popup on slot ${slot}: ${JSON.stringify(popups)}`);
  }
}
