package main

import (
	"bytes"
	_ "embed"
)

//go:embed client_compat/capture.js
var clientCaptureJS []byte

// patchCaptureShow teaches the shipped battle screen to play a capture (BT)
// like the original client's capture states (oft.cpp 35..46): the target is
// seized at the hit frame and spins, the capturer pauses and then drags it
// home slowly; a success shows "Success" with the happy motion and the target
// leaves only after it; a failure breaks free on the way (or at home), shows
// "Fail" with the angry motion while the target walks back. The scheduling is
// client/src/capture.ts (client_compat/capture.js is its type-stripped copy,
// checked by TestClientCaptureScriptMatchesSource) and captureSteps mirrors
// client/src/battle.ts. A client that no longer matches keeps its own playback.
func patchCaptureShow(battle []byte) []byte {
	patched := replaceClientScript(battle, shippedCaptureSteps, patchedCaptureSteps)
	if patched == nil {
		return nil
	}
	capture := bytes.ReplaceAll(clientCaptureJS, []byte("export function"), []byte("function"))
	capture = bytes.ReplaceAll(capture, []byte("export const"), []byte("const"))
	return append(append(patched, '\n'), capture...)
}

const shippedCaptureSteps = `  /**
   * 捕捉（oft.cpp 35..45）：走到敌人面前做攻击动作，命中帧冒"Capture!"，然后拖着敌人往回走；
   * 成功时回到原位冒"Get!!"、敌人消失；失败时敌人挣脱，冒"Fail..."、生气一下再走回去。
   */
          captureSteps(a         , e             )         {
    const t = this.fighters.get(e.target);
    if (!t) return [];
    const front = ()                   => {
      const dx = a.homeX - t.homeX, dy = a.homeY - t.homeY, len = Math.hypot(dx, dy) || 1;
      return [t.homeX + dx / len * 50, t.homeY + dy / len * 50];
    };
    const steps         = [this.moveStep(a, front, 350)];
    let hit = false, at = 0;
    steps.push((now) => {
      if (at === 0) {
        at = now;
        a.dir = dirToward(t.x - a.x, t.y - a.y);
        a.play(ANIM.ATTACK, now, false, () => { hit = true; this.popup(a, this.vnow, { icon: CG.ICON_CAPTURE }); });
      }
      if (!hit && now - at > 2500) hit = true;
      return hit && now - at > 500;
    });
    // 拖着敌人往回走：敌人跟在身后
    const pull = e.ok ? 1 : 0.4;
    const ax = a.x, ay = a.y;
    let from = 0;
    steps.push((now) => {
      if (from === 0) { from = now; a.play(ANIM.WALK, now, true); t.play(ANIM.WALK, now, true); a.dir = (a.dir + 4) & 7; }
      const k = Math.min(1, (now - from) / 900) * pull;
      a.x = ax + (a.homeX - ax) * k; a.y = ay + (a.homeY - ay) * k;
      t.x = t.homeX + (a.x - ax); t.y = t.homeY + (a.y - ay);
      return now - from >= 900 * pull;
    });
    if (e.ok) {
      steps.push(this.waitStep(900, (now) => {
        a.play(ANIM.STAND, now, true); a.dir = a.homeDir();
        t.gone = true;
        this.popup(a, now, { icon: CG.ICON_GET });
        if (a.f.slot === this.me && !this.quick) this.host.captured(); // 抓到宠物的音乐（oft.cpp 8675：play_bgm(0)）
      }));
    } else {
      steps.push(this.waitStep(700, (now) => { this.popup(a, now, { icon: CG.ICON_FAIL }); a.play(ANGRY, now, true); }));
      steps.push((now) => { t.play(ANIM.STAND, now, true); return true; });
      steps.push(this.moveStep(t, () => [t.homeX, t.homeY], 300));
      steps.push(this.moveStep(a, () => [a.homeX, a.homeY], 300, false));
      steps.push(this.waitStep(80, () => { a.dir = a.homeDir(); t.dir = t.homeDir(); }));
    }
    return steps;
  }

`

const patchedCaptureSteps = `  /**
   * 捕捉（原版 oft.cpp 35..46，排程在 capture.ts）：走到敌人面前做攻击动作，命中帧冒"Capture"，敌人被抓住、原地转圈；
   * 动作播完停一下，再慢慢拖着转圈的敌人走回原位。成功时冒"Success"、高兴一阵子，敌人这时才消失；
   * 失败时敌人在路上挣脱（或到了原位才失败），冒"Fail"、生气，敌人自己走回去。
   */
          captureSteps(a         , e             )         {
    const t = this.fighters.get(e.target);
    if (!t) return [];
    const HAPPY = 7; // loadsprbin.h ANIM_HAPPY
    const motions = { walk: ANIM.WALK, stand: ANIM.STAND, damage: ANIM.DAMAGE, happy: HAPPY, angry: ANGRY };
    const front = ()                   => {
      const dx = a.homeX - t.homeX, dy = a.homeY - t.homeY, len = Math.hypot(dx, dy) || 1;
      return [t.homeX + dx / len * 64, t.homeY + dy / len * 64]; // case 35：距离 ≤ 32×2 就到了
    };
    const walkIn = this.walkStep(a, front);
    let home              = null, at = 0, hit = false;
    return [captureRunner(a, t, e.ok, {
      walkIn,
      swing: (now, impact) => {
        if (at === 0) {
          at = now;
          a.dir = dirToward(t.x - a.x, t.y - a.y);
          a.play(ANIM.ATTACK, now, false, () => {
            if (hit) return;
            hit = true;
            sfx(damageSe(a.hitMarker), a.x); // case 36：play_damage
            impact(this.vnow);
          });
        }
        if (!hit && now - at > 2500) { hit = true; impact(now); } // 动画数据没到时也不能卡住
        return hit && (a.idle(this.host.assets, now) || now - at > 4000);
      },
      walkHome: (now) => (home ??= this.walkStep(a, () => [a.homeX, a.homeY]))(now),
      play: (who, motion, now) => (who === "capturer" ? a : t).play(motions[motion], now, true),
      popup: (icon, now) => this.popup(a, now, { icon: icon === "capture" ? CG.ICON_CAPTURE : icon === "success" ? CG.ICON_GET : CG.ICON_FAIL }),
      caught: () => { if (a.f.slot === this.me && !this.quick) this.host.captured(); }, // 抓到宠物的音乐（case 38：play_bgm(0)）
      gone: () => { t.gone = true; },
      dirToward,
      homeDir: (who) => (who === "capturer" ? a : t).homeDir(),
    }, battleSpeed())];
  }

`
