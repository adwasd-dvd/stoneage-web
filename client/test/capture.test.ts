// 捕捉（BT）演出排程的单元测试。运行：node client/test/capture.test.ts
import { CAPTURE_ANGRY, CAPTURE_FRAME, CAPTURE_HAPPY, CAPTURE_PAUSE, captureRunner, type CaptureBody, type CaptureHooks } from "../src/capture.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

// 捕捉者在 (400, 400)，敌人在 (100, 100)；走过去 10 帧，攻击动作第 3 帧命中、第 8 帧播完
function run(okCapture: boolean, rnd: () => number) {
  const a: CaptureBody = { x: 400, y: 400, homeX: 400, homeY: 400, dir: 7 };
  const t: CaptureBody = { x: 100, y: 100, homeX: 100, homeY: 100, dir: 3 };
  const log: { at: number; what: string }[] = [];
  const dirs: number[] = [];
  const frame = (now: number) => Math.round(now / CAPTURE_FRAME);
  let swingAt = -1, homeFrom: [number, number] | null = null, homeAt = 0;
  const hooks: CaptureHooks = {
    walkIn: (now) => {
      if (frame(now) < 10) return false;
      a.x = 145; a.y = 145; // 敌人面前 64 像素
      return true;
    },
    swing: (now, impact) => {
      if (swingAt < 0) swingAt = now;
      if (frame(now - swingAt) >= 3) impact(now);
      return frame(now - swingAt) >= 8;
    },
    walkHome: (now) => {
      if (!homeFrom) { homeFrom = [a.x, a.y]; homeAt = now; log.push({ at: frame(now), what: "walkHome" }); }
      const k = Math.min(1, (now - homeAt) / 200);
      a.x = homeFrom[0] + (a.homeX - homeFrom[0]) * k; a.y = homeFrom[1] + (a.homeY - homeFrom[1]) * k;
      return k >= 1;
    },
    play: (who, motion, now) => log.push({ at: frame(now), what: `${who}:${motion}` }),
    popup: (icon, now) => log.push({ at: frame(now), what: `popup:${icon}` }),
    caught: (now) => log.push({ at: frame(now), what: "caught" }),
    gone: (now) => log.push({ at: frame(now), what: "gone" }),
    dirToward: (dx, dy) => (dx > 0 ? 3 : 7) + (dy === 0 ? 0 : 0),
    homeDir: (who) => (who === "capturer" ? 7 : 3),
  };
  const step = captureRunner(a, t, okCapture, hooks, 1, rnd);
  let f = 0;
  const pos: { f: number; ax: number; tx: number }[] = [];
  for (; f < 3000; f++) {
    const done = step(f * CAPTURE_FRAME);
    dirs.push(t.dir);
    pos.push({ f, ax: a.x, tx: t.x });
    if (done) break;
  }
  const at = (what: string) => log.find((l) => l.what === what)?.at ?? -1;
  return { a, t, log, at, end: f, dirs, pos };
}

{
  const r = run(true, () => 0.5);
  const hit = r.at("popup:capture");
  ok(hit === 13, `命中帧冒 Capture（第 ${hit} 帧）`);
  ok(r.at("target:damage") === hit, "命中时敌人被抓住、改成挨打的动作");
  const spin = r.dirs.slice(hit, hit + 8);
  ok(new Set(spin).size === 8, `被抓住的敌人原地转圈：${spin.join(",")}`);
  const dragStart = r.at("capturer:walk");
  ok(dragStart === 10 + 8 + CAPTURE_PAUSE, `攻击动作播完再停 ${CAPTURE_PAUSE} 帧才往回拖（第 ${dragStart} 帧）`);
  const mid = r.pos[dragStart + 30];
  ok(Math.abs(mid.ax - 145 - 30 * 2 / Math.SQRT2) < 1, `每帧 2 像素慢慢拖回去：${mid.ax}`);
  ok(Math.abs((mid.ax - mid.tx) - 45) < 1, "敌人跟在后面，距离不变");
  const arrive = r.at("popup:success");
  ok(arrive > dragStart && r.a.x === 400 && r.a.y === 400, `回到原位冒 Success（第 ${arrive} 帧）`);
  ok(r.at("caught") === arrive && r.at("capturer:happy") === arrive, "这时放抓宠音乐、做高兴的动作");
  ok(r.at("gone") === arrive + CAPTURE_HAPPY, `敌人在 ${CAPTURE_HAPPY} 帧后才消失（第 ${r.at("gone")} 帧）`);
  ok(r.end === r.at("gone"), "敌人消失这一步才结束");
  ok(r.at("popup:fail") < 0, "成功时没有 Fail");
}
{
  // 路上第 20 帧挣脱
  let n = 0;
  const r = run(false, () => (n++ === 20 ? 0 : 0.5));
  const dragStart = r.at("capturer:walk");
  const broke = r.at("popup:fail");
  ok(broke === dragStart + 20, `拖回去的路上挣脱（第 ${broke} 帧，开始拖是第 ${dragStart} 帧）`);
  ok(r.at("capturer:angry") === broke && r.at("target:walk") === broke, "挣脱时冒 Fail、生气，敌人马上走回去");
  ok(r.log.some((l) => l.what === "walkHome" && l.at === broke + CAPTURE_ANGRY), `生气 ${CAPTURE_ANGRY} 帧后才走回原位`);
  ok(r.t.x === 100 && r.t.y === 100 && r.t.dir === 3, "敌人回到原位、朝回原来的方向");
  ok(r.a.x === 400 && r.a.y === 400 && r.a.dir === 7, "捕捉者回到原位、朝回原来的方向");
  ok(r.at("popup:success") < 0 && r.at("gone") < 0, "失败时敌人不会消失");
}
{
  // 一直没挣脱：到了原位才失败
  const r = run(false, () => 0.5);
  const fail1 = r.at("popup:fail");
  ok(fail1 > 0 && r.log.filter((l) => l.what === "popup:fail").length === 1, "到了原位才冒一次 Fail");
  ok(r.pos[fail1].ax === 400, "失败时捕捉者已经在原位");
  ok(!r.log.some((l) => l.what === "walkHome"), "已经在原位，不再走");
  ok(r.t.x === 100 && r.end >= fail1 + CAPTURE_ANGRY, "敌人走回原位、生气播完才结束");
}

if (fail) { console.log(`${fail} 项失败`); process.exit(1); }
