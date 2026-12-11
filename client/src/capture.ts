// 捕捉（BT）的演出排程，不碰画面，方便单元测试。
// 对照原版客户端 oft.cpp 的捕捉状态 35..46：
// 走到敌人面前做攻击动作；命中帧冒"Capture"，敌人被抓住（挨打的动作、原地一直转圈）；
// 攻击动作播完再停 60 帧，然后以每帧 2 像素（ATR_SPD 8）拖着敌人走回原位，敌人跟在后面继续转圈。
// 成功：回到原位冒"Success"、放抓宠音乐、高兴的动作 255 帧，敌人在旁边转圈，这段结束才消失。
// 失败：拖回的路上每帧有 1/101 的机会挣脱（客户端自己掷骰，服务端只给成败）；
// 挣脱时转身面向敌人，到原位还没挣脱就在原位，冒"Fail"、生气 100 帧；
// 敌人同时以每帧 4 像素（ATR_SPD 16）走回原位；挣脱的人生气完再转回去走回原位。

/** 画面上的一个角色（battle.ts 的 Fighter 有这些栏位） */
export interface CaptureBody { x: number; y: number; homeX: number; homeY: number; dir: number }

export type CaptureMotion = "walk" | "stand" | "damage" | "happy" | "angry";

export interface CaptureHooks {
  /** 捕捉者走到敌人面前；回 true 表示到了 */
  walkIn(now: number): boolean;
  /** 攻击动作；命中帧时呼叫 impact（最多一次）。回 true 表示动作播完 */
  swing(now: number, impact: (now: number) => void): boolean;
  /** 挣脱后生气完，转回去走回原位；回 true 表示到了 */
  walkHome(now: number): boolean;
  play(who: "capturer" | "target", motion: CaptureMotion, now: number): void;
  popup(icon: "capture" | "success" | "fail", now: number): void;
  /** 回到原位、抓到了（放抓宠音乐） */
  caught(now: number): void;
  /** 被抓走的敌人离场 */
  gone(now: number): void;
  dirToward(dx: number, dy: number): number;
  homeDir(who: "capturer" | "target"): number;
}

export const CAPTURE_FRAME = 1000 / 60;
export const CAPTURE_PAUSE = 60;   // 攻击动作播完后停的帧数（case 36 → 37）
export const CAPTURE_HAPPY = 255;  // 成功后高兴的帧数（case 44）
export const CAPTURE_ANGRY = 100;  // 失败后生气的帧数（case 40 → 41）
export const CAPTURE_DRAG = 2;     // 拖回去每帧的像素（ATR_SPD 8）
export const CAPTURE_RETURN = 4;   // 敌人挣脱后走回去每帧的像素（ATR_SPD 16）
export const CAPTURE_BREAK = 101;  // 拖回去时每帧 Rnd(0, 100) == 0 就挣脱

type Phase = "walk" | "swing" | "pause" | "drag" | "success" | "fail" | "done";

/**
 * 把一次捕捉排成一步：回 true 表示整段演出结束。
 * speed 是走动的速度倍数（rules.battleSpeed），rnd 回 [0, 1)，用来决定挣脱的那一帧。
 */
export function captureRunner(a: CaptureBody, t: CaptureBody, ok: boolean, hooks: CaptureHooks,
  speed = 1, rnd: () => number = Math.random): (now: number) => boolean {
  let phase: Phase = "walk";
  let at = 0;                 // 这一段开始的时刻
  let impacted = false;
  let spinFrom = -1, spinDir = 0; // 敌人被抓住的时刻与当时的方向：之后每帧转一格
  let ax = 0, ay = 0, tx = 0, ty = 0, dist = 0, breakAt = Infinity;
  let turned = false, angryDone = false, capturerHome = false, targetHome = false;
  let tFrom: [number, number] = [0, 0], tDist = 0;
  const px = (perFrame: number) => perFrame * speed / CAPTURE_FRAME; // 每毫秒的像素
  const frames = (ms: number) => Math.floor(ms / CAPTURE_FRAME + 1e-6); // 经过了几帧
  const spin = (now: number) => {
    if (spinFrom >= 0) t.dir = (spinDir + frames(now - spinFrom)) & 7;
  };
  const impact = (now: number) => {
    if (impacted) return;
    impacted = true;
    hooks.popup("capture", now);
    hooks.play("target", "damage", now);
    spinFrom = now; spinDir = t.dir;
  };
  const enter = (p: Phase, now: number) => { phase = p; at = now; };
  const startFail = (now: number) => {
    enter("fail", now);
    spinFrom = -1;
    if (turned) a.dir = (a.dir + 4) & 7; // 挣脱：转身看着逃走的敌人
    hooks.popup("fail", now);
    hooks.play("capturer", "angry", now);
    hooks.play("target", "walk", now);
    tFrom = [t.x, t.y];
    tDist = Math.hypot(t.homeX - t.x, t.homeY - t.y);
    if (tDist > 0) t.dir = hooks.dirToward(t.homeX - t.x, t.homeY - t.y);
  };
  return (now) => {
    switch (phase) {
      case "walk":
        if (!hooks.walkIn(now)) return false;
        enter("swing", now);
      // falls through
      case "swing": {
        const done = hooks.swing(now, impact);
        spin(now);
        if (!done) return false;
        impact(now); // 动画没有命中帧（例如动画数据没到）时在播完时抓住
        enter("pause", now);
        return false;
      }
      case "pause":
        spin(now);
        if (frames(now - at) < CAPTURE_PAUSE) return false;
        enter("drag", now);
        ax = a.x; ay = a.y; tx = t.x; ty = t.y;
        dist = Math.hypot(a.homeX - ax, a.homeY - ay);
        if (dist > 0) a.dir = hooks.dirToward(a.homeX - ax, a.homeY - ay);
        hooks.play("capturer", "walk", now);
        if (!ok) {
          // 第几帧挣脱：到原位还没挣脱就在原位失败
          const steps = Math.ceil(dist / CAPTURE_DRAG);
          for (let k = 0; k < steps; k++) if (Math.floor(rnd() * CAPTURE_BREAK) === 0) { breakAt = k; break; }
        }
      // falls through
      case "drag": {
        const want = (now - at) * px(CAPTURE_DRAG);
        const broke = want >= breakAt * CAPTURE_DRAG; // breakAt 只在到原位之前的那几帧里
        const moved = Math.min(dist, broke ? breakAt * CAPTURE_DRAG : want);
        const k = dist > 0 ? moved / dist : 1;
        a.x = ax + (a.homeX - ax) * k; a.y = ay + (a.homeY - ay) * k;
        t.x = tx + (a.x - ax); t.y = ty + (a.y - ay); // 敌人跟在后面，距离不变
        spin(now);
        if (broke) { turned = true; startFail(now); return false; }
        if (moved < dist) return false;
        a.x = a.homeX; a.y = a.homeY; a.dir = hooks.homeDir("capturer");
        if (!ok) { startFail(now); return false; }
        enter("success", now);
        hooks.popup("success", now);
        hooks.play("capturer", "happy", now);
        hooks.caught(now);
        return false;
      }
      case "success":
        spin(now);
        if (frames(now - at) < CAPTURE_HAPPY) return false;
        hooks.gone(now);
        hooks.play("capturer", "stand", now);
        phase = "done";
        return true;
      case "fail": {
        if (!targetHome) {
          const moved = Math.min(tDist, (now - at) * px(CAPTURE_RETURN));
          const k = tDist > 0 ? moved / tDist : 1;
          t.x = tFrom[0] + (t.homeX - tFrom[0]) * k; t.y = tFrom[1] + (t.homeY - tFrom[1]) * k;
          if (moved >= tDist) {
            targetHome = true;
            t.x = t.homeX; t.y = t.homeY; t.dir = hooks.homeDir("target");
            hooks.play("target", "stand", now);
          }
        }
        if (!angryDone) {
          if (frames(now - at) < CAPTURE_ANGRY) return false;
          angryDone = true;
          if (turned) { a.dir = (a.dir + 4) & 7; hooks.play("capturer", "walk", now); }
          else { capturerHome = true; hooks.play("capturer", "stand", now); }
        }
        if (!capturerHome && hooks.walkHome(now)) {
          capturerHome = true;
          a.dir = hooks.homeDir("capturer");
          hooks.play("capturer", "stand", now);
        }
        if (!capturerHome || !targetHome) return false;
        phase = "done";
        return true;
      }
      default:
        return true;
    }
  };
}
