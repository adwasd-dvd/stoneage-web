import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const url = pathToFileURL(process.argv[2]);
const { Field } = await import(url);
const { ItemWindow, battleItems } = await import(new URL("items.js", url));
const { fillDefaults } = await import(new URL("proto.gen.js", url));
const handlers = {};
const net = { on(t, h) { (handlers[t] ??= []).push(h); }, send() {} };
const emit = (t, msg) => handlers[t].forEach(h => h(fillDefaults({t, ...msg})));
const assets = {
  anim(id) { return id < 101877 ? null : {actions:[{ticks:6,frames:[[id,0,0,0],[id+100,0,0,0]]}]}; },
  image(id) { return {page:0,set:0,x:id,y:0,ox:0,oy:0,w:10,h:10}; },
  page() { return {}; },
};
const field = new Field(assets, net);
const floor = {floor:1000, width:8, height:8, x:3, y:3, name:"test"};
emit("Self", {id:1,sprite:100000,name:"self"});
emit("EnterFloor", floor);
const draw = now => field.build(now, 800, 600, []);
const effect = (animation, floor=1000) => emit("MapEffect", {floor,effect:8,animation});
const sent = [];
const win = new ItemWindow({level:()=>1, trans:()=>0, use:(...args)=>sent.push(args)});
const item = {id:20764,slot:9,field:2,target:0,level:0,usable:true,equip:-1,image:33738};
assert.deepEqual(battleItems({items:[item]}),[]);
win.click(9,item); win.click(9,item);
assert.deepEqual(sent,[[9,0]]);
effect(101883,2000);
assert.equal(draw(0).length,0);
Math.random = () => 0.4;
effect(101878);
assert.equal(draw(10)[0].u,101878);
assert.equal(draw(60).length,1);
effect(101883);
const next = draw(110);
assert.deepEqual(next.map(q => q.u),[101978,101883]);
assert.equal(next[0].y,24);
emit("BattleStart",{});
assert.equal(draw(220).length,0);
effect(101877);
assert.equal(draw(330)[0].u,101877);
emit("EnterFloor",floor);
assert.equal(draw(440).length,0);
effect(101883);
for (let now=500; now<100000; now+=100) assert.ok(draw(now).length<=26);
emit("MapEffect",{floor:1000});
assert.equal(draw(100100).length,0);

// Cold landings include the zero-origin rectangle even with omitted x1/y1.
const requests = [];
net.send = m => { if (m.t === "MapReq") requests.push(m); };
const dest = {...floor, floor:2000, mapVer:"a"};
const landing = {x2:8,y2:8,tiles:Array(64).fill(4),objs:Array(64).fill(0),walk:"1".repeat(64)};
emit("EnterFloor",{...dest,landing});
assert.equal(field.walk[27],2);
await new Promise(resolve => setTimeout(resolve, 10));
assert.equal(requests.length,0);
emit("EnterFloor",floor);
emit("EnterFloor",dest);
assert.equal(field.cacheWait,0);
assert.equal(field.walk[27],2);
emit("EnterFloor",{...dest,mapVer:"b"});
assert.equal(field.walk[27],0);
await new Promise(resolve => setTimeout(resolve, 10));
assert.ok(requests.some(r => r.floor === dest.floor));
const saved = new Map();
globalThis.localStorage = {getItem:k=>saved.get(k),setItem:(k,v)=>saved.set(k,v)};
field.seen = Uint8Array.from({length:960003},(_,i)=>Number(i%3===0));
field.seenDirty = true;
field.saveSeen();
assert.deepEqual(field.loadSeen(field.seen.length),field.seen);
