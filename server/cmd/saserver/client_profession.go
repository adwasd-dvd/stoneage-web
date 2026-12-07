package main

import _ "embed"

//go:embed client_compat/profession_battle.js
var clientProfessionBattle []byte

func patchProfessionBattle(battle []byte) []byte {
	updated := replaceClientScript(battle,
		`export class BattleScreen {`, `import { professionMenu, submitProfession, syncProfessionBattleMP } from "./profession_battle.js";

export class BattleScreen {
  professionSkills = [];
  professionPage = null;
  professionPick = null;`,
		`    this.me = m.mySlot;`, `    this.me = m.mySlot;
    this.professionSkills = m.watch ? [] : (m.professionSkills ?? []);`,
		`      i = j;
    }
  }`, `      i = j;
    }
    syncProfessionBattleMP(this, m);
  }`,
		`this.selecting && !this.capturing && !this.magicItem)) {`, `this.selecting && !this.capturing && !this.magicItem && !this.professionPick)) {`,
		`const on = !(this.selecting && !this.capturing && !this.magicItem);`, `const on = !(this.selecting && !this.capturing && !this.magicItem && !this.professionPick);`,
		`    if (this.magicItem) this.magicTarget(this.magicItem);`, `    if (professionMenu(this, ui, FONT)) return;
    if (this.magicItem) this.magicTarget(this.magicItem);`,
		`    this.selecting = false; this.capturing = false; this.itemMenu = false; this.magicMenu = false; this.magicItem = null; this.petChange = false;`, `    this.selecting = false; this.capturing = false; this.itemMenu = false; this.magicMenu = false; this.magicItem = null; this.petChange = false;
    this.professionPage = null; this.professionPick = null;`,
		`    if (ui.mouse.rightClicked) { this.selecting = false; return; }`, `    if (ui.mouse.rightClicked) { this.offButtons(); return; }`,
		`const boomerang = !this.capturing && this.host.inventory()`, `const boomerang = !this.professionPick && !this.capturing && this.host.inventory()`,
		`      if ((this.capturing ? a.f.slot < 10 : a.f.slot === this.me) || a.dead`, `      if (this.professionPick && Math.floor(a.f.slot / 10) === Math.floor(this.me / 10)) continue;
      if ((this.capturing ? a.f.slot < 10 : a.f.slot === this.me) || a.dead`,
		`        const kind = this.capturing ? "capture" : "attack";`, `        if (this.professionPick) {
          submitProfession(this, this.professionPick, a.f.slot);
          return;
        }
        const kind = this.capturing ? "capture" : "attack";`,
		`      case "absorb":
        // 光之精灵`, `      case "feint":
        break;
      case "absorb":
        // 光之精灵`,
		`      case "vanish":
        // 守之精灵`, `      case "parry":
        sfx(hitSe, t.x);
        this.hitMark(t, now, true, false);
        this.popup(t, now, { text: String(e.damage), color: FONT.RED });
        t.play(ANIM.GUARD, now);
        t.shakeUntil = now + 8 * FRAME;
        break;
      case "vanish":
        // 守之精灵`,
		`      case "reflect": {`, `      case "trap": {
        sfx(hitSe, a.x);
        this.hitMark(a, now, false, false);
        this.popup(a, now, { text: String(e.damage), color: FONT.RED });
        a.hp = e.actorHp;
        a.play(ANIM.DAMAGE, now);
        a.shakeUntil = now + 32 * FRAME;
        if (e.petDamage > 0) this.popup(a, now, { text: String(e.petDamage), color: FONT.RED, dy: 25 });
        if (a.f.rideMaxHp > 0) {
          a.rideHp = e.rideHp;
          if (e.fall) {
            a.f.sprite = a.f.fallSprite;
            if (a.f.slot === this.me) this.host.chat("你的座骑受伤过重，已退出战斗。", FONT.YELLOW);
          }
        }
        if (a.hp <= 0) {
          a.dead = true;
          a.status = 0;
          if (e.fly) {
            a.motion = null;
            sfx(11, a.x);
            const dx = a.x - t.x, dy = a.y - t.y, len = Math.hypot(dx, dy) || 1;
            a.fly = [dx / len * 63 / FRAME, dy / len * 63 / FRAME];
            if (a.f.slot === this.me) this.host.chat("你被击飞了！", FONT.YELLOW);
          } else {
            this.knockback(a, t, now, true, true);
          }
        }
        return;
      }
      case "reflect": {`,
		`        const name = ["回避", "攻", "防", "敏"][e.stat - 37] ?? "";`,
		`        if (e.stat === 1) {
          steps.push(this.waitStep(350, (now) => {
            t.hp = e.hp;
            this.popup(t, now, { text: String(Math.abs(e.statVal)), color: FONT.RED });
          }));
          break;
        }
        const name = ["回避", "攻", "防", "敏"][e.stat - 37] ?? "";`,
		`      this.animOnce(userEffect, a.x, a.y, now);`,
		`      const readyEffect = Number(first.att?.split("|")[5]) || userEffect;
      this.animOnce(readyEffect, a.x, a.y, now);`)
	if updated == nil {
		return battle
	}
	return updated
}
