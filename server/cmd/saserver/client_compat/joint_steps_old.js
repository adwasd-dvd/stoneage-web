  /**
   * 合击（原版 ATT_SYNCHRONOUS）：全组同时走到目标面前，等最后一人到了才由第一人出手；
   * 每一下的命中帧放出下一人，出手互相重叠；每人打完自己就走回去。
   * 非最后一下只定住目标，最后一下带合计伤害，才有击退、倒下或击飞。
   */
          jointSteps(group               )         {
    const t = this.fighters.get(group[0].target);
    if (!t) return [];
    const last = group[group.length - 1];
    const members = group.flatMap((e) => {
      const a = this.fighters.get(e.actor);
      return a && !a.gone ? [{ e, a }] : [];
    });
    const { sum, petSum, final } = jointTotals(group, members.map(() => true));
    // 合计这一下：目标的 HP、倒下、击飞、落马看整组最后一条事件（服务端在最后一人身上一次结算）
    const total = (e             )              => ({ ...e, result: e.result === "critical" ? "critical" : "normal",
      damage: sum, petDamage: petSum, hp: last.hp, status: last.status, rideHp: last.rideHp,
      dead: last.dead, fly: last.fly, fall: last.fall, guarded: false });
    const steps         = [this.waitStep(1, (now) => this.showSkill(group[0].skill, now))];
    if (members.length === 0) {
      // 参加者都不在画面上：仍要显示合计伤害并结算目标
      steps.push(this.waitStep(1, (now) => {
        t.hp = last.hp; t.status = last.status; t.rideHp = last.rideHp;
        if (sum > 0) { this.popup(t, now, { text: String(sum), color: FONT.RED }); t.play(ANIM.DAMAGE, now); }
        if (last.fly || last.dead) { t.dead = true; t.status = 0; this.die(t, now); }
      }));
      return steps;
    }
    const front = (a         )                   => {
      const dx = a.homeX - t.homeX, dy = a.homeY - t.homeY, len = Math.hypot(dx, dy) || 1;
      return [t.homeX + dx / len * 64, t.homeY + dy / len * 64];
    };
    const actors               = members.map(({ e, a }) => {
      const walk = this.walkStep(a, () => front(a));
      let at = 0, hit = false, home              = null;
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
        if (!redirected || sum > 0) this.applyHit(total(redirected ? { ...e, actorHp: a.hp } : e), t, a, now, se);
        else { t.hp = last.hp; t.status = last.status; }
        return;
      }
      if (redirected) { this.applyHit({ ...e, hp: t.hp, status: t.status, rideHp: t.rideHp }, t, a, now, se); return; }
      // 非最后一下：只有数字、火花与 HIT_STOP，不扣血、不击退
      const crit = e.result === "critical";
      sfx(se, t.x);
      this.hitMark(t, now, false, crit);
      this.popup(t, now, { text: String(e.damage), color: crit ? FONT.YELLOW : FONT.RED });
      t.play(ANIM.DAMAGE, now);
      t.shakeUntil = now + (crit ? 32 : 8) * FRAME;
    }));
    return steps;
  }
