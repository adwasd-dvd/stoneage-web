import {execFileSync} from 'node:child_process';
import {readFileSync} from 'node:fs';
import {stripTypeScriptTypes} from 'node:module';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';

const source=execFileSync('python3',['-IB','worker_patch.py'],{input:readFileSync(0),encoding:'utf8'});
assert.equal(createHash('sha256').update(source).digest('hex'),
  'd98d564e52d11b2642d1a1b630555f08b1653d20e4af357615338dec1931b6eb');
const block=source.slice(source.indexOf('  const blockingRun ='), source.indexOf('  if (await blockingRun(!automatic))'));
const code=stripTypeScriptTypes(block);
const mod=await import('data:text/javascript,'+encodeURIComponent(`
 const HOLDS_CHAT={},QUEUE_HOLDING_RUN_STATUSES=['running','queued'];
 const CHAT_WAITING_RUN_TRIGGERS=['routine','bot_message'];
 const tx={run:{findFirst: arg=>arg.where}};
 export function condition(id, person) {
   const input={botId:id,threadId:'t'};
   ${code}
   return blockingRun(person).AND;
 }`));
process.env.RAKAZO_FAIR_TICKET_BOTS='seat1,seat2';
assert.equal(mod.condition('seat1',false),undefined);
assert.equal(mod.condition('seat1',true).NOT.startedAt,null);
assert.equal(mod.condition('seat1',true).NOT.status,'queued');
assert.ok(mod.condition('seat1',true).NOT.trigger.in.includes('tickets'));
assert.ok(!mod.condition('seat',true).NOT.trigger.in.includes('tickets'));
console.log('PASS opt-in steering and unchanged automatic turns');
