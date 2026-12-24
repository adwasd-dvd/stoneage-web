// STW 146 (chat), 185 (phrase picker), 188-1569 (quiz).
// Session only. Use the field clock; never queue a burst after a hidden tab.
const stwColors = ["白","水蓝","紫","蓝","黄","绿","红","灰","深蓝","深绿"];
const stwPalette = ["#111","#00666b","#9c1386","#204ea7","#795500","#306900","#a61717","#555","#3b448e","#006d3f"];

function stwSpeech(a) {
  const s = stwTeamSession(a);
  return s.speech ??= { seconds:3, cycle:false, nextColor:0, blocked:new Set(), status:"" };
}

function stwSpeechNote(a, message) {
  const speech = stwSpeech(a);
  speech.status = message;
  speech.view?.sync();
  if (a.chatShortcut) a.chatShortcut.textContent = speech.job ? "聊天专页 · 自动中" : "聊天";
  if (a.chatStop) a.chatStop.hidden = !speech.job;
  if (a.chatStopMini) a.chatStopMini.hidden = !speech.job;
}

export function stwSpeechStop(a, message = "自动说话已停止") {
  const speech = a.teamSession?.speech;
  if (!speech?.job) return;
  speech.job = null;
  stwSpeechNote(a, message);
}

function stwSpeechText(a) {
  const text = a.chatDraft.value.trim();
  if (!text || text.length > 120 || text.startsWith("/") || /[\u0000-\u001f\u007f]/.test(a.chatDraft.value)) return "";
  return text;
}

export function stwSpeechArm(a, now) {
  if (!a.powered || !a.key) return;
  const speech = stwSpeech(a), text = stwSpeechText(a);
  if (!text) return stwSpeechNote(a,"请填写单行普通文字，不能发送指令。");
  const self = a.host.state().field?.self;
  if (!self || !a.host.sendNearby) return stwSpeechNote(a,"请先回到游戏地图。");
  speech.job = { text, selfID:self.id, due:now + speech.seconds * 1000 };
  stwSpeechNote(a,"自动说话已开 · 附近");
}

export function stwSpeechSend(a, now, timed = false) {
  if (!a.powered || !a.key) return;
  const speech = stwSpeech(a), job = speech.job;
  if (timed && (!job || now < job.due)) return;
  const text = stwSpeechText(a), state = a.host.state();
  if (job && (!text || job.text !== text || state.field?.self?.id !== job.selfID))
    return stwSpeechStop(a,"发言内容或角色已变化，自动说话已停止。");
  if (!text) return stwSpeechNote(a,"请填写单行普通文字，不能发送指令。");
  if (job) job.due = now + speech.seconds * 1000;
  const chosen = a.phrasePicker.color.value;
  const color = speech.cycle ? speech.nextColor : chosen === "" ? undefined : Number(chosen);
  if (state.battle || state.blocked || state.field?.locked || state.field?.waitingWarp ||
      !a.host.sendNearby?.(text,color)) {
    stwSpeechNote(a,job ? "当前不便发言，等待下一次间隔。" : "请先回到空闲的地图画面。");
    return;
  }
  if (speech.cycle) speech.nextColor = (speech.nextColor + 1) % stwColors.length;
  stwSpeechNote(a,job ? "自动说话中 · 附近" : "已发送 · 附近");
}

function stwSpeechLog(s) {
  const speech = s.speech, log = speech?.view?.log;
  if (!log) return;
  log.replaceChildren();
  if (!s.record) return;
  for (const line of [...s.lines].reverse()) {
    if (speech.blocked.has(line.source)) continue;
    const row = element("div",line.text,log);
    row.style.color = stwPalette[line.color] || stwPalette[0];
  }
  log.scrollTop = log.scrollHeight;
}

function stwChatWindow(body,a) {
  const session = stwTeamSession(a), speech = stwSpeech(a);
  const root = element("div","",body,{class:"stw-room"});
  const live = () => a.powered && !!a.key && a.teamSession === session &&
    a.info?.body === body && a.infoTab === "聊天" && root.isConnected;
  const left = element("div","",root,{class:"stw-room-main"});
  const log = element("div","",left,{class:"stw-room-log",role:"log","aria-label":"聊天内容","data-stw":"146-1480",tabindex:"0"});
  log.title = "本次登录最近 20 条 · 过滤仅影响本页";
  const line = element("form","",left,{class:"stw-room-line"});
  const input = element("input","",line,{maxlength:120,autocomplete:"off","aria-label":"附近发言",placeholder:"附近发言 · 回车发送","data-stw":"146-1197"});
  const drafts = element("datalist","",left,{id:"stw-chat-phrases"});
  for (const text of session.templates ?? []) element("option","",drafts,{value:text});
  input.setAttribute("list",drafts.id);
  input.value = a.chatDraft.value;
  input.oninput = () => {
    if (!live()) return;
    a.chatDraft.value = input.value;
    stwSpeechStop(a);
  };
  element("button","发送",line,{type:"submit","data-stw":"146-1451"});
  line.onsubmit = event => {
    event.preventDefault();
    if (live() && !event.isComposing && input.value === a.chatDraft.value) stwSpeechSend(a,performance.now());
  };
  const status = element("output","",left,{role:"status"});
  const side = element("div","",root,{class:"stw-room-side"});
  const display = element("div","",side,{class:"stw-room-display"});
  const show = stwBox(display,"显示聊天内容",session.record,"146-1453");
  show.onchange = () => {
    if (!live()) return;
    session.record = show.checked;
    if (!session.record) session.lines = [];
    stwTeamLines(session);
  };
  element("button","清除屏幕文字",display,{type:"button","data-stw":"146-1445"}).onclick = () => {
    if (!live()) return;
    session.lines = [];
    stwTeamLines(session);
    a.host.clearChatDisplay?.();
  };
  const filters = stwGroup(side,"屏蔽显示设定");
  for (const [name,id] of [["系统",1534],["队友",1320],["自己",1535],["其他",1537]]) {
    const box = stwBox(filters,name,speech.blocked.has(name),"146-"+id);
    box.onchange = () => {
      if (!live()) return;
      if (box.checked) speech.blocked.add(name); else speech.blocked.delete(name);
      stwSpeechLog(session);
    };
  }
  const options = stwGroup(side,"");
  const on = stwBox(options.firstElementChild,"自动说话",!!speech.job,"146-1446");
  const interval = element("label","间隔",options,{"data-stw":"146-1468"});
  const seconds = element("input","",interval,{type:"number",min:1,max:60,step:1,inputmode:"numeric","aria-label":"间隔秒数","data-stw":"146-1447"});
  seconds.value = String(speech.seconds);
  element("span","秒",interval);
  const color = stwSelect(options,"颜色",a.phrasePicker.color.value,[["","游戏"],...stwColors.map((x,i)=>[String(i),x])],"146-1194");
  const cycle = stwBox(options,"七彩说话",speech.cycle,"146-1448");
  color.disabled = cycle.checked;
  seconds.onchange = () => {
    if (!live()) return;
    const value = Number(seconds.value);
    if (Number.isInteger(value) && value >= 1 && value <= 60) {
      speech.seconds = value;
      if (speech.job) speech.job.due = performance.now()+value*1000;
    }
    seconds.value = String(speech.seconds);
  };
  cycle.onchange = () => {
    if (!live()) return;
    speech.cycle = cycle.checked;
    speech.nextColor = 0;
    color.disabled = cycle.checked;
  };
  color.onchange = () => { if (live()) a.phrasePicker.color.value = color.value; };
  on.onchange = () => {
    if (!live()) return;
    if (on.checked) stwSpeechArm(a,performance.now());
    else stwSpeechStop(a);
  };
  speech.view = {log, sync() {
    on.checked = !!speech.job;
    if (input.value !== a.chatDraft.value) input.value = a.chatDraft.value;
    color.value = a.phrasePicker.color.value;
    status.textContent = speech.status || "";
    status.hidden = !speech.status;
  }};
  speech.view.sync();
  stwSpeechLog(session);
}

// Only actual question windows are eligible. No join, payment, or reward clicks.
function stwQuizControls(a,box) {
  const enabled = a.quizEnabled = stwBox(box,"自动猜谜",false,"188-1569");
  const note = a.quizNote = element("output","",box,{role:"status"});
  enabled.onchange = () => {
    enabled.checked = !!(a.powered && a.key && enabled.checked);
    note.textContent = enabled.checked ? "请手动报名，未认出的题目请自行作答。" : "";
  };
}

function stwQuizReply(a,m) {
  if (m.seq !== 285) {
    a.quizLast = null;
    return null;
  }
  if (!a.powered || !a.key || !a.quizEnabled?.checked || a.serverTask || a.run) return null;
  if (a.quizLast?.id === m.id && a.quizLast.text === m.text) return null;
  const reply = stwQuizAnswer(m);
  a.quizLast = {id:m.id,text:m.text};
  a.quizNote.textContent = reply ? "已作答 · " + reply.selection : "答案不确定，请手动作答。";
  return reply;
}
