package main

import (
	"bytes"
	_ "embed"
	"slices"
)

//go:embed client_compat/joint.js
var clientJointJS []byte

// clientJointStepsOld is jointSteps, comment included, as the H5 build of
// 097c3cc6 (the 7640 client) has it: every strike but the last drops its
// needle recoil.
//
//go:embed client_compat/joint_steps_old.js
var clientJointStepsOld []byte

// patchJointRecoil teaches that build the recoil of an earlier strike (#344)
// and, like a build from between the two fixes, the mount HP of an attacker
// caught by a trap (#2727). Only an exact whole method of either version, the
// one jointSteps in the client, is replaced; the edits are the ones in
// client/src/battle.ts. Any other client gets nil.
func patchJointRecoil(battle []byte) []byte {
	recoil := replaceClientScript(clientJointStepsOld,
		`{ ...e, actorHp: a.hp }`, `{ ...e, actorHp: a.hp, recoil: undefined }`,
		`      t.shakeUntil = now + (crit ? 32 : 8) * FRAME;
`, `      t.shakeUntil = now + (crit ? 32 : 8) * FRAME;
      // 针刺外皮不等合计，打中就反伤（BATTLE_DamageSub）：出手的人当场挨这一下，目标的 HP 仍留到最后一下
      if (e.recoil) {
        const back                       = e.recoil;
        this.applyHit({ ...e, damage: 0, petDamage: 0, rideHp: 0, status: 0, fall: false, dead: false, fly: 0, ...back,
          actor: t.f.slot, target: a.f.slot, hp: e.actorHp, actorHp: t.hp, result: "normal", skill: "针刺外皮",
          guardian: -1, guarded: false, mpDamage: 0, effect: 0, recoil: undefined }, a, t, now, se);
      }
`)
	steps := replaceClientScript(recoil,
		`      if (redirected) { this.applyHit({ ...e, hp: t.hp, status: t.status, rideHp: t.rideHp }, t, a, now, se); return; }
`,
		`      // 陷阱的 rideHp 是踩中的人自己的骑宠；其余几种不带骑宠体力，目标的留到最后一下
      if (redirected) { this.applyHit({ ...e, hp: t.hp, status: t.status, rideHp: e.result === "trap" ? e.rideHp : t.rideHp }, t, a, now, se); return; }
`)
	if steps == nil {
		return nil
	}
	old := clientJointStepsOld
	if bytes.Contains(battle, recoil) {
		old = recoil
	}
	// With two methods in the client there is no telling which one plays, and a
	// declaration can be written in any number of ways. So the name may appear
	// only in the method replaced and in its one known call.
	before, after, found := bytes.Cut(battle, old)
	if !found {
		return nil
	}
	rest := bytes.Replace(slices.Concat(before, []byte("\n"), after), []byte(clientJointCall), nil, 1)
	if bytes.Contains(rest, []byte("jointSteps")) {
		return nil
	}
	return slices.Concat(before, steps, after)
}

// clientJointCall is the only use of jointSteps in every build that has it.
const clientJointCall = "        this.queue.push(...this.jointSteps(ev.slice(i, j + 1)));\n"

// clientComboLoop is how the v0.2.3 client groups strikes: by one fighter only.
const clientComboLoop = `      let j = i;
      while (j < ev.length - 1 && ev[j].combo && ev[j + 1].actor === ev[i].actor) j++;`

// patchJointCombo teaches the shipped battle screen to play a multi-fighter
// combo (BATTLE_Combo's single "BY" block) like the original client's
// ATT_SYNCHRONOUS: everyone walks in and waits for the last arrival, each
// swing starts at the previous impact frame, each member walks home after
// its own swing, and only the final hit carries the summed damage. The
// scheduling is client/src/joint.ts (client_compat/joint.js is its
// type-stripped copy, checked by TestClientJointScriptMatchesSource) and
// jointSteps mirrors client/src/battle.ts. Battle events of one combo share
// their "joint" number. The v0.2.3 client knows nothing of joints; one that
// does only gets patchJointRecoil, never a second playback. One that matches
// neither, or mixes the two, keeps its own.
func patchJointCombo(battle []byte) []byte {
	// The checks below look for names as plain text. Only a backslash can spell
	// a fixed name in another way, and no known client has one in this file.
	if bytes.IndexByte(battle, '\\') >= 0 {
		return nil
	}
	if bytes.Contains(battle, []byte("joint")) {
		if bytes.Contains(battle, []byte(clientComboLoop)) {
			return nil // the native grouping beside a joint playback: a mix
		}
		return patchJointRecoil(battle)
	}
	patched := replaceClientScript(battle,
		clientComboLoop,
		`      let j = i;
      if (ev[i].joint > 0 && ev[i].kind === "attack") {
        // 合击（BATTLE_Combo 的 BY 段）：原版 ATT_SYNCHRONOUS 的演出
        while (j < ev.length - 1 && ev[j + 1].joint === ev[i].joint) j++;
        this.queue.push(...this.jointSteps(ev.slice(i, j + 1)));
        i = j;
        continue;
      }
      while (j < ev.length - 1 && ev[j].combo && ev[j + 1].actor === ev[i].actor) j++;`,
		`  /** 攻击（含连击、反击、守护）：`,
		`  /**
   * 合击（原版 ATT_SYNCHRONOUS）：全组同时走到目标面前，等最后一人到了才由第一人出手；
   * 每一下的命中帧放出下一人，出手互相重叠；每人打完自己就走回去。
   * 非最后一下只定住目标，最后一下带合计伤害，才有击退、倒下或击飞。
   */
          jointSteps(group ) {
    const t = this.fighters.get(group[0].target);
    if (!t) return [];
    const last = group[group.length - 1];
    const members = group.flatMap((e) => {
      const a = this.fighters.get(e.actor);
      return a && !a.gone ? [{ e, a }] : [];
    });
    const { sum, petSum, final } = jointTotals(group, members.map(() => true));
    // 合计这一下：目标的 HP、倒下、击飞、落马看整组最后一条事件（服务端在最后一人身上一次结算）
    const total = (e) => ({ ...e, result: e.result === "critical" ? "critical" : "normal",
      damage: sum, petDamage: petSum, hp: last.hp, status: last.status, rideHp: last.rideHp,
      dead: last.dead, fly: last.fly, fall: last.fall, guarded: false });
    const steps = [this.waitStep(1, (now) => this.showSkill(group[0].skill, now))];
    if (members.length === 0) {
      // 参加者都不在画面上：仍要显示合计伤害并结算目标
      steps.push(this.waitStep(1, (now) => {
        t.hp = last.hp; t.status = last.status; t.rideHp = last.rideHp;
        if (sum > 0) { this.popup(t, now, { text: String(sum), color: FONT.RED }); t.play(ANIM.DAMAGE, now); }
        if (last.fly || last.dead) { t.dead = true; t.status = 0; this.die(t, now); }
      }));
      return steps;
    }
    const front = (a) => {
      const dx = a.homeX - t.homeX, dy = a.homeY - t.homeY, len = Math.hypot(dx, dy) || 1;
      return [t.homeX + dx / len * 64, t.homeY + dy / len * 64];
    };
    const actors = members.map(({ e, a }) => {
      const walk = this.walkStep(a, () => front(a));
      let at = 0, hit = false, home = null;
      return {
        walk,
        swing: (now, impact) => {
          if (at === 0) {
            at = now;
            a.dir = dirToward(t.x - a.x, t.y - a.y);
            a.play(ANIM.ATTACK, now, false, (part, n) => { if (part === n && !hit) { hit = true; impact(this.vnow); } });
          }
          if (!hit && now - at > 2500) { hit = true; impact(now); } // 动画数据没到时也不能卡住
          return hit && (a.idle(this.host.assets, now) || now - at > 4000);
        },
        // 被反射或陷阱打倒的人自己倒下（motion），不走回去
        back: (now) => {
          if (!home) {
            if (a.dead || a.dying || a.motion) return true;
            home = this.walkStep(a, () => [a.homeX, a.homeY]);
          }
          if (!home(now)) return false;
          a.dir = a.homeDir();
          return true;
        },
      };
    });
    steps.push(jointRunner(actors, (k, now) => {
      const { e, a } = members[k];
      const se = damageSe(a.hitMarker);
      if (e.damage > 0 || e.result === "vanish" || e.result === "absorb") a.freeze(now, (e.result === "critical" ? 32 : 8) * FRAME);
      const redirected = NOT_SUMMED.has(e.result);
      if (k === final) {
        if (redirected) this.applyHit(e, t, a, now, se);
        if (!redirected || sum > 0) this.applyHit(total(redirected ? { ...e, actorHp: a.hp, recoil: undefined } : e), t, a, now, se);
        else { t.hp = last.hp; t.status = last.status; }
        return;
      }
      // 陷阱的 rideHp 是踩中的人自己的骑宠；其余几种不带骑宠体力，目标的留到最后一下
      if (redirected) { this.applyHit({ ...e, hp: t.hp, status: t.status, rideHp: e.result === "trap" ? e.rideHp : t.rideHp }, t, a, now, se); return; }
      // 非最后一下：只有数字、火花与 HIT_STOP，不扣血、不击退
      const crit = e.result === "critical";
      sfx(se, t.x);
      this.hitMark(t, now, false, crit);
      this.popup(t, now, { text: String(e.damage), color: crit ? FONT.YELLOW : FONT.RED });
      t.play(ANIM.DAMAGE, now);
      t.shakeUntil = now + (crit ? 32 : 8) * FRAME;
      // 针刺外皮不等合计，打中就反伤（BATTLE_DamageSub）：出手的人当场挨这一下，目标的 HP 仍留到最后一下
      if (e.recoil) {
        const back                        = e.recoil;
        this.applyHit({ ...e, damage: 0, petDamage: 0, rideHp: 0, status: 0, fall: false, dead: false, fly: 0, ...back,
          actor: t.f.slot, target: a.f.slot, hp: e.actorHp, actorHp: t.hp, result: "normal", skill: "针刺外皮",
          guardian: -1, guarded: false, mpDamage: 0, effect: 0, recoil: undefined }, a, t, now, se);
      }
    }));
    return steps;
  }

  /** 攻击（含连击、反击、守护）：`)
	if patched == nil {
		return nil
	}
	joint := bytes.ReplaceAll(clientJointJS, []byte("export function"), []byte("function"))
	joint = bytes.ReplaceAll(joint, []byte("export const"), []byte("const"))
	return append(append(patched, '\n'), joint...)
}
