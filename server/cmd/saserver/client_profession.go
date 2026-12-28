package main

import (
	"bytes"
	_ "embed"
)

//go:embed client_compat/profession_battle.js
var clientProfessionBattle []byte

func patchProfessionBattle(battle []byte) []byte {
	const oldPetOut = `          rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0, fallSprite: 0 };`
	const newPetOut = `          rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0, fallSprite: 0, pet: true };`
	switch {
	case bytes.Count(battle, []byte(newPetOut)) == 1 && !bytes.Contains(battle, []byte(oldPetOut)):
		// Current clients already mark the fighter summoned by PetOut.
	case bytes.Count(battle, []byte(oldPetOut)) == 1 && !bytes.Contains(battle, []byte(newPetOut)):
		battle = replaceClientScript(battle, oldPetOut, newPetOut)
	default:
		return nil
	}
	strikes, stepping := professionStrikes(battle)
	if strikes == "" {
		return battle
	}
	updated := replaceClientScript(battle,
		`export class BattleScreen {`, `import { professionMenu, syncProfessionBattleMP } from "./profession_battle.js";

export class BattleScreen {
  professionSkills = [];
  professionPage = null;
  professionPick = null;
  professionCharging = false;
  forgottenPetSkills = 0;
  petSkillForgotten(slot) { return slot >= 0 && !!(this.forgottenPetSkills & (1 << slot)); }`,
		`    this.me = m.mySlot;`, `    this.me = m.mySlot;
    this.professionCharging = false;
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
		`    if (this.sent) return;
    // 面板从右边滑入`, `    if (this.sent) return;
    if (this.professionCharging) {
      this.submit("none", -1);
      return;
    }
    // 面板从右边滑入`,
		`    this.selecting = false; this.capturing = false; this.itemMenu = false; this.magicMenu = false; this.magicItem = null; this.petChange = false;`, `    this.selecting = false; this.capturing = false; this.itemMenu = false; this.magicMenu = false; this.magicItem = null; this.petChange = false;
    this.professionPage = null; this.professionPick = null;`,
		`      switch (m.magicTarget) {
        case M_MYSELF: return s === me;`, `      if (this.professionPick?.targetMode === 12) return this.fighters.get(s)?.f.pet === true;
      if (this.professionPick && m.magicTarget !== M_ALLMYSIDE && m.magicTarget !== M_OTHER && side(s) === mine) return false;
      switch (m.magicTarget) {
        case M_MYSELF: return s === me;`,
		`skills: pet.info.skills } : null,`,
		`skills: pet.info.skills.filter((skill) => !this.petSkillForgotten(skill.slot)) } : null,`,
		`const s = pet.info.skills.find((x) => x.slot === this.petSkill);`,
		`const s = pet.info.skills.find((x) => x.slot === this.petSkill && !this.petSkillForgotten(x.slot));`,
		`const usable = s.field !== FIELD_MAP;`,
		`const usable = s.field !== FIELD_MAP && !this.petSkillForgotten(s.slot);`,
		`      case "stat": {`, `      case "profession_boundary":
        steps.push(this.waitStep(1, () => { a.f.boundary = e.statVal ?? 0; }));
        break;
      case "stat": {`,
		`          if (e.petDamage > 0) this.popup(a, now, { text: String(e.petDamage), color: FONT.PURPLE, dy: 25 });
          a.play(ANIM.DAMAGE, now);`,
		`          if (e.petDamage > 0) this.popup(a, now, { text: String(e.petDamage), color: FONT.PURPLE, dy: 25 });
          if (e.fall) a.f.sprite = a.f.fallSprite;
          if (e.dead) {
            a.dead = true; a.status = 0;
            this.die(a, now);
          } else {
            a.play(ANIM.DAMAGE, now);
          }`,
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
		`        const name = ["回避", "攻", "防", "敏"][e.stat - 37] ?? "";`,
		`        if (e.stat === 1) {
          steps.push(this.waitStep(350, (now) => {
            t.hp = e.hp;
            this.popup(t, now, { text: String(Math.abs(e.statVal)), color: FONT.RED });
          }));
          break;
        }
        const name = ["回避", "攻", "防", "敏"][e.stat - 37] ?? "";`,
		`        this.skillIcon(a, first.icon, now);
        if (first.kind === "counter")`, `        this.skillIcon(a, first.icon, now);
        if (first.effect) this.animOnce(first.effect, a.x, a.y - 48, now);
        if (first.kind === "counter")`,
		strikes, stepping,
		`    const def = this.host.assets.anim(id);
    const act = def && findAction(def, 0, ANIM.STAND);`, `    if (id > 0 && id < 100000) {
      this.fx.push({ at: now, ms: 600, draw: (_progress, age) => { if (age >= 0) this.host.ui.image(id, x, y); } });
      return 600;
    }
    const def = this.host.assets.anim(id);
    const act = def && findAction(def, 0, ANIM.STAND);`,
		`      this.animOnce(userEffect, a.x, a.y, now);`,
		`      const readyEffect = Number(first.att?.split("|")[5]);
      if (readyEffect) this.animOnce(readyEffect, a.x - 8, a.y - 51, now);
      else this.animOnce(userEffect, a.x, a.y, now);`)
	if updated == nil {
		return battle
	}
	updated = patchProfessionBattleStatus(updated)
	if updated == nil {
		return battle
	}
	if !bytes.Contains(updated, []byte(`      case "trap": {`)) {
		updated = replaceClientScript(updated,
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
      case "reflect": {`)
		if updated == nil {
			return battle
		}
	}
	return updated
}

func patchProfessionBattleStatus(battle []byte) []byte {
	const boundary = `      if (a.f.boundary > 0 && a.f.boundary < ELEM.length && !a.dead) {
        this.host.ui.texts.push({ x: a.x, y: a.y - 46, text: ELEM[a.f.boundary] + "结界", color: FONT.AQUA, align: "center" });
      }
`
	const statusName = `({11: "水附体", 12: "冰箭降敏", 13: "嗜血蛊", 14: "恐惧", 17: "遗忘", 18: "挑拨",
          19: "灼烧", 20: "霜冻", 21: "电击", 22: "火附体", 23: "冰附体", 24: "雷附体"})[a.status]`
	const modern = `        const control = CONTROL_STATUS[a.status];`
	if bytes.Contains(battle, []byte(modern)) {
		return replaceClientScript(battle,
			`      // 异常状态动画（katino）
      if (!a.dead) {`, boundary+`      // 异常状态动画（katino）
      if (!a.dead) {`,
			modern, `        const control = `+statusName+` ?? CONTROL_STATUS[a.status];`)
	}
	return replaceClientScript(battle,
		`      if (a.status > 0 && !a.dead) this.animAt(STATUS_SPR[a.status], a.x, a.y - 64, now);`,
		boundary+`      const professionStatus = `+statusName+`;
      if (professionStatus && !a.dead) {
        this.host.ui.texts.push({ x: a.x, y: a.y - 64, text: professionStatus, color: FONT.AQUA, align: "center" });
      } else if (a.status > 0 && !a.dead) this.animAt(STATUS_SPR[a.status], a.x, a.y - 64, now);`)
}

func patchProfessionField(main, menus []byte) ([]byte, []byte) {
	withCommand := replaceClientScript(main,
		`    statUp: (stat) => app.net?.send({ t: "StatUp", stat }),`,
		`    professionFieldUse: (slot) => app.net?.send({ t: "ProfessionFieldUse", slot }),
    statUp: (stat) => app.net?.send({ t: "StatUp", stat }),`)
	withMenu := replaceClientScript(menus,
		`export class Menus {`, `import { professionFieldWindow } from "./profession_battle.js";

export class Menus {`,
		`    if (this.statusPage === 1) { this.statusPartyWindow(); return; }`,
		`    if (this.statusPage === 2) { professionFieldWindow(this, FONT); return; }
    if (this.statusPage === 1) { this.statusPartyWindow(); return; }`,
		`    const num = (v        , w        ) => String(v).padStart(w, " "); // 原版 sprintf "%8d" 等（宋体半角等宽）`,
		`    if (st.professionFieldSkills?.length && ui.text(wx + 116, wy + 8, "职业技能", FONT.AQUA, "st-profession")) {
      this.statusPage = 2;
      this.host.uiSe(202);
    }
    const num = (v        , w        ) => String(v).padStart(w, " "); // 原版 sprintf "%8d" 等（宋体半角等宽）`)
	if len(withCommand) == 0 || len(withMenu) == 0 {
		return main, menus
	}
	return withCommand, withMenu
}

// professionStrikes finds the start of the loop over the targets in the
// client's attackSteps and returns it with the walk from one target to the
// next. The walk is declared before the loop and read inside it, so the two
// change as one piece of text, and that piece has to be in the method that
// declares the t0 and front it uses, with no comment or template opened on the
// way. A client that differs gets "" and none of the profession changes.
func professionStrikes(battle []byte) (old, stepping string) {
	const method = "\n          attackSteps("
	for _, lookup := range []string{"this.fighters.get", "this.who"} { // the second since #2751
		loop := `    for (const e of group) {
      const t = ` + lookup + `(e.target);
      if (!t) continue;
`
		text := loop + "      const g = e.guardian"
		switch bytes.Count(battle, []byte(text)) {
		case 0:
			continue
		case 1:
		default:
			return "", ""
		}
		if bytes.Count(battle, []byte(method)) != 1 {
			return "", ""
		}
		start, end := bytes.Index(battle, []byte(method)), bytes.Index(battle, []byte(text))
		if start > end {
			return "", ""
		}
		before := battle[start:end]
		for _, needed := range []string{"\n    const t0 = " + lookup + "(first.target);\n    if (!t0) return [];\n", "\n    const front = ("} {
			if !bytes.Contains(before, []byte(needed)) {
				return "", ""
			}
		}
		for _, ends := range []string{"\n  }\n", "/*", "*/", "`"} {
			if bytes.Contains(before, []byte(ends)) {
				return "", ""
			}
		}
		old = text
		stepping = "    let previousTarget = t0;\n" + loop + `      if (t !== previousTarget) steps.push(this.walkStep(a, () => front(t)));
      previousTarget = t;
      const g = e.guardian`
	}
	return old, stepping
}
