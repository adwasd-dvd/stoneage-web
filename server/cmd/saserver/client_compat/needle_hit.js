          applyHit(e             , t         , a         , now        , hitSe = damageSe(a.hitMarker)) {
    switch (e.result) {
      case "dodge": {
        // 闪避：往攻击者的反方向一闪再回来（SE 8）；攻击者正站在面前，所以就是背着他退一步
        sfx(8, t.x);
        const hx = t.x, hy = t.y;
        this.popup(t, now, { icon: CG.ICON_MISS });
        const dx = hx - a.x, dy = hy - a.y, len = Math.hypot(dx, dy);
        if (len > 0) { t.x = hx + dx / len * 30; t.y = hy + dy / len * 22; } else { t.x = hx - 24; t.y = hy - 18; }
        setTimeout(() => { t.x = hx; t.y = hy; }, 250);
        return;
      }
      case "miss":
        sfx(8, t.x);
        this.popup(t, now, { icon: CG.ICON_MISS });
        break;
      case "guard":
        sfx(hitSe, t.x);
        this.popup(t, now, { icon: CG.ICON_GUARD, dy: 16, stay: true });
        this.hitMark(t, now, true, false);
        t.play(ANIM.GUARD, now);
        break;
      case "vanish":
        // 守之精灵（ATT_BALLIA）：SPR_barrior 盖在目标 y-32，没有数字、没有受伤动作，但有火花与声音、抖 8 帧
        sfx(hitSe, t.x);
        this.animOnce(FX.BARRIER, t.x, t.y - 32, now);
        this.hitMark(t, now, false, false);
        t.shakeUntil = now + 8 * FRAME;
        break;
      case "absorb":
        // 光之精灵（ATT_ABSORPTION）：SPR_kyusyu，伤害变成绿字回血（y-64），有火花与声音、抖 8 帧
        sfx(hitSe, t.x);
        this.animOnce(FX.ABSORB, t.x, t.y - 32, now);
        this.hitMark(t, now, false, false);
        this.popup(t, now, { text: String(e.damage), color: FONT.GREEN });
        t.shakeUntil = now + 8 * FRAME;
        break;
      case "reflect": {
        // 镜之精灵（ATT_REFLEX）：SPR_mirror 盖在目标身上，攻击者自己挨这一下：红字、受伤动作、抖 32 帧，死了就倒
        this.animOnce(FX.MIRROR, t.x, t.y - 32, now);
        sfx(hitSe, a.x);
        this.hitMark(a, now, false, false);
        this.popup(a, now, { text: String(e.damage), color: FONT.RED });
        a.play(ANIM.DAMAGE, now);
        a.shakeUntil = now + 32 * FRAME;
        if (e.actorHp <= 0) { a.dead = true; a.status = 0; a.dying = true; a.deadAt = 0; this.knockback(a, t, now, true, true); }
        break;
      }
      default: {
        const crit = e.result === "critical";
        sfx(hitSe, t.x);
        this.hitMark(t, now, e.guarded, crit);
        this.popup(t, now, { text: String(e.damage), color: crit ? FONT.YELLOW : FONT.RED });
        if (e.mpDamage > 0) this.popup(t, now, { text: String(e.mpDamage), color: FONT.YELLOW, dy: 14 });
        t.play(e.guarded ? ANIM.GUARD : ANIM.DAMAGE, now);
        // hit stop：原地抖 8 帧（会心 32），然后被击退 52.5 像素（会心 81）、停 16 帧再走回原位（oft.cpp case 10..14）
        t.shakeUntil = now + (crit ? 32 : 8) * FRAME;
        if (!e.fly && !e.guarded) this.knockback(t, a, now, crit, !!e.dead);
      }
    }
    t.hp = e.hp; t.status = e.status;
    if (t.f.rideMaxHp > 0 && t.rideHp > 0) {
      // BATTLE_DamageSub：骑宠分到的伤害（BH 的 p），骑宠 HP 到 0 就落马，换回人的形象
      if (e.petDamage > 0) this.popup(t, now, { text: String(e.petDamage), color: FONT.RED, dy: 25 });
      t.rideHp = e.rideHp;
      if (e.fall) {
        t.rideHp = 0;
        t.f.sprite = t.f.fallSprite;
        if (t.f.slot === this.me) this.host.chat("你的座骑受伤过重，已退出战斗。", FONT.YELLOW);
      }
    }
    if (e.actorHp > a.hp) this.popup(a, now, { text: String(e.actorHp - a.hp), color: FONT.GREEN });
    a.hp = e.actorHp;
    if (e.fly) {
      t.motion = null;
      // 击飞（oft.cpp case 55：ATT_AKO1 / AKO2）：朝攻击者的反方向以每帧 63 像素飞出画面（SE 11），飞出去就离场；服务端已把他请出战斗
      t.dead = true; t.status = 0; t.play(ANIM.DAMAGE, now);
      sfx(11, t.x);
      const dx = t.x - a.x, dy = t.y - a.y, len = Math.hypot(dx, dy) || 1;
      t.fly = [dx / len * 63 / FRAME, dy / len * 63 / FRAME];
      if (t.f.slot === this.me) this.host.chat("你被击飞了！", FONT.YELLOW);
    } else if (e.dead) {
      t.dead = true; t.status = 0;
      if (!this.quick) this.slowUntil = Math.max(this.slowUntil, now + Math.max(0, t.shakeUntil - now)); // 打倒的瞬间到他抖完：慢动作
      // 走回原位后才倒下（VCT_NO_DIE）；没有击退动作（防御中、无效……）就直接倒
      if (t.motion) t.dying = true; else this.die(t, now);
    }
  }
