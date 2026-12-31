// Node 24. Only run the transformation of the pinned upstream file. No app/DB access.
import {execFileSync} from 'node:child_process';
import {readFileSync} from 'node:fs';
import {stripTypeScriptTypes} from 'node:module';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';

const input = readFileSync(0);
const source = execFileSync('python3',['-IB','worker_patch.py'], {input,encoding:'utf8'});
assert.equal(createHash('sha256').update(source).digest('hex'),
  '9421ed615d6db91d4a07eee6960e7ad2db487dc673eaed17ad80e5bc55de1f96');
const code = stripTypeScriptTypes(source.slice(source.indexOf('export const CHAT_WAIT_MS')));
// Exercise upstream functions with inert DB/job adapters. This is not a DB integration test.
const mod = await import('data:text/javascript,' + encodeURIComponent(`
 const CHAT_WAITING_RUN_TRIGGERS=['routine','bot_message'];
 const PERSON_RUN_TRIGGERS=['user','follow_up','reaction','messaging'];
 const APP_CONNECTION_FOLLOW_UP_NONCE_PREFIX='app-connected:', GROUP_HANDOFF_NONCE_PREFIX='group-stage:';
 const QUEUE_HOLDING_RUN_STATUSES=['queued','running','leased'];
 const groupHandoffStage=()=>undefined,HOLDS_CHAT={NOT:{trigger:'routine',routine:{is:{inChat:false}}}};
 const wakeRun=(jobs,id,opts)=>jobs.push([id,opts]), bestEffort=(_,promise)=>promise;
` + code));
const seat = {trigger:'tickets',botId:'seat1',status:'queued',startedAt:null,clientNonce:null,
  id:'job2',taskId:'work2',threadId:'thread1',wakeAt:null,createdAt:new Date(123)};
const first = patch=>mod.isWaitingForFirstChatTurn({...seat,...patch});
const where = patch=>mod.claimWaitsForChat({...seat,...patch},new Date(200)).thread.runs.none;
for (const key of ['', '*', 'seat10']) {
  process.env.RAKAZO_FAIR_TICKET_BOTS=key;
  assert.equal(first({}),false);
  assert.equal(first({trigger:'bot_message'}),true);
  assert.equal(where({}).OR.length,3);
}
process.env.RAKAZO_FAIR_TICKET_BOTS='seat1,seat2';
assert.ok(first({}));
assert.ok(!first({startedAt:new Date()}));
assert.ok(!first({trigger:'user'}));
assert.ok(!first({botId:'seat3'}));
const w=where({});
assert.equal(w.botId,'seat1');
assert.equal(w.id.not,'job2');
assert.deepEqual(w.OR[2].trigger.in,['tickets','bot_message']);
assert.equal(w.OR[2].retryOfRunId,null);
assert.deepEqual(w.OR[2].attempts,{none:{}});
assert.equal(w.OR[2].OR[1].id.lt,'job2');
assert.ok(w.OR[3].OR[2].trigger.in.includes('user'));
assert.deepEqual(where({trigger:'bot_message'}),w);
const jobs=[];
let query, busy=true;
const deps={jobs,prisma:{run:{
  findUnique:async()=>({status:'queued'}),
  findFirst:async arg=>{
    query=arg.where;
    return busy?{id:'job1'}:null;
  }
}}};
await mod.holdRunForChat(deps,seat);
assert.equal(jobs.length,1);
assert.equal(jobs[0][0],'job2');
assert.ok(jobs[0][1].at instanceof Date);
await mod.passCancelledChatTurn(deps,seat);
assert.ok(query.OR[0].trigger.in.includes('tickets'));
assert.equal(query.retryOfRunId,null);
assert.deepEqual(query.attempts,{none:{}});
assert.equal(jobs[1][0],'job1');
busy=false;
await mod.holdRunForChat(deps,seat);
assert.equal(jobs.length,2);
await mod.startNextRunWaitingOnChat(deps,{...seat,botId:'seat3'});
assert.ok(!query.OR[0].trigger.in.includes('tickets'));
console.log('PASS opt-in, first claim, older receipts, hold, cancellation, wake, retry exclusion, isolation');
