// Input is piped to a disposable, network-isolated app container with a fresh PG peer.
// This harness never accepts a database URL. The DB has only synthetic queue columns.
import {stripTypeScriptTypes} from 'node:module';
import {createHash} from 'node:crypto';
import assert from 'node:assert/strict';
import {registerHooks} from 'node:module';
registerHooks({resolve(spec,ctx,next){try{return next(spec,ctx)}catch(e){if(!spec.endsWith('.js')||!ctx.parentURL?.includes('/db/src/generated/'))throw e;return next(spec.slice(0,-3)+'.ts',ctx)}}});
const {PrismaClient}=await import('./src/generated/prisma/client.ts');
const {PrismaPg}=await import('@prisma/adapter-pg');
console.log('client',typeof PrismaClient,typeof PrismaPg);
assert.equal(process.env.DATABASE_URL,undefined);
const db=new PrismaClient({adapter:new PrismaPg({host:'127.0.0.1',port:55439,user:'postgres',database:'queue_fixture'})});
const source=Buffer.from(process.env.QUEUE_TS,'base64').toString();
assert.equal(createHash('sha256').update(source).digest('hex'),'9421ed615d6db91d4a07eee6960e7ad2db487dc673eaed17ad80e5bc55de1f96');
const code=stripTypeScriptTypes(source.slice(source.indexOf('export const CHAT_WAIT_MS')));
const mod=await import('data:text/javascript,'+encodeURIComponent(`
 const CHAT_WAITING_RUN_TRIGGERS=['routine','bot_message'];
 const PERSON_RUN_TRIGGERS=['user','follow_up','reaction','messaging'];
 const APP_CONNECTION_FOLLOW_UP_NONCE_PREFIX='app-connected:', GROUP_HANDOFF_NONCE_PREFIX='group-stage:';
 const QUEUE_HOLDING_RUN_STATUSES=['queued','running','leased','waiting_takeover'];
 const groupHandoffStage=()=>undefined,HOLDS_CHAT={NOT:{trigger:'routine',routine:{is:{inChat:false}}}};
 const wakeRun=(jobs,id,opts)=>jobs.push([id,opts]), bestEffort=(_,promise)=>promise;
`+code));
process.env.RAKAZO_FAIR_TICKET_BOTS='pm';
const start=new Date(10000),now=new Date(20000);
async function make(thread,id,trigger,bot='pm',delay=null) {
 const key=thread+id;
 await db.$executeRaw`INSERT INTO threads VALUES (${thread}) ON CONFLICT DO NOTHING`;
 await db.$executeRaw`INSERT INTO runs (id,"threadId","botId",trigger,status,"createdAt","wakeAt") VALUES
  (${key},${thread},${bot},${trigger},'queued',${start},${delay})`;
 return {id:key,botId:bot,threadId:thread,trigger,startedAt:null,status:'queued',clientNonce:null,createdAt:start};
}
function take(run) {
 return db.$transaction(async tx=>{
  const wait=mod.isWaitingForFirstChatTurn(run);
  if(wait)await tx.$queryRaw`SELECT id FROM threads WHERE id=${run.threadId} FOR NO KEY UPDATE`;
  return (await tx.run.updateMany({where:{id:run.id,status:'queued',
    OR:[{wakeAt:null},{wakeAt:{lte:now}}],...(wait?{AND:[mod.claimWaitsForChat(run,now)]}:{})},
    data:{status:'running',startedAt:now}})).count;
 });
}
try {
 for(let i=0;i<24;i++) {
  const thread='trial'+i;
  const first=await make(thread,'a',i%2?'bot_message':'tickets');
  const second=await make(thread,'b',i%3?'tickets':'bot_message');
  const contenders=i%4<2?[first,second]:[second,first];
  const results=await Promise.all(contenders.map(take));
  assert.deepEqual(results,contenders.map(r=>Number(r===first)));
 }
 console.log('24/24 same-time races');
 const delayed=new Date(Date.now()+60000);
 const a=await make('held','a','bot_message','pm',delayed);
 const b=await make('held','b','tickets');
 assert.equal(await take(b),0);
 await db.run.updateMany({where:{id:a.id},data:{status:'cancelled'}});
 assert.equal(await take(b),1);
 const ticket=await make('human','a','tickets');
 await make('human','z','user');
 assert.equal(await take(ticket),0);
 const c=await make('retry','a','bot_message','pm',delayed);
 await db.run.updateMany({where:{id:c.id},data:{retryOfRunId:'prior'}});
 const d=await make('retry','b','tickets','pm',delayed);
 const jobs=[];
 await mod.passCancelledChatTurn({prisma:db,jobs},{...c,id:'closed'});
 assert.deepEqual(jobs.map(j=>j[0]),[d.id]);
 const other=await make('legacy','a','bot_message','other');
 assert.equal(await take(other),1);
 assert.equal(await take(await make('legacy','b','tickets','other')),1);
 console.log('PASS held receipt, cancellation, person, retry exclusion, wake and default legacy overlap');
} finally {await db.$disconnect()}
