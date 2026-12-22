// STW 1.13, #2540. One snapshot, two independent candidates. Only battle.js
// submits them. No weighting, retries or optimistic inventory changes here.
export function stwChoose(s, c, magicTargetSlot, petTargetSlot) {
  const p = c.stw, me = c.me, pet = me + 5, side = me < 10 ? 20 : 21, other = 41 - side;
  const fighter = slot => {
    const x = c.fighters.get(slot);
    return x && !x.gone ? x : null;
  };
  const human = fighter(me), active = fighter(pet);
  const out = { kind: "skip", target: -1, item: -1, label: "", chat: [], pet: [-1, -1], key: "", petKey: "" };
  const reasons = [];
  const attack = () => stwEnemy(c, p.order, p.names);
  if (!human || attack() < 0) return out;
  const send = (kind, target, label, item = -1) => {
    Object.assign(out, { kind, target, label, item });
    return true;
  };
  const inv = [...c.inv].sort((a, b) => a.slot - b.slot);
  const items = inv.filter(i => i.slot >= 9 && i.slot <= 23 && i.field !== 2);
  const spells = inv.filter(i => i.slot >= 0 && i.slot < 9 && i.magic && i.magicField !== 2);
  const canPay = i => i && canCastInBattle(human) && i.magicMp <= human.mp;
  const healing = key => {
    const cfg = p.targets[key];
    const near = (info, hp, max) => info?.nextExp > 0 && info.nextExp >= info.exp &&
      info.nextExp - info.exp < p.nearLevel && hp > 0 && hp < max;
    if (p.nearBattle && active && near(c.pet, active.hp, active.maxHp)) return pet;
    if (p.nearRide && near(c.stwRide, human.rideHp, human.rideMaxHp)) return me;
    return stwTarget(c, cfg, cfg.hp, cfg.petHP);
  };
  const mp = (limit) => {
    if (!p.mpItem || !(human.mp < limit)) return false;
    const i = items.find(i => i.battleRecovery === "mp" && [0, 1, 2].includes(i.target % 100));
    return i && send("item", i.target % 100 === 2 ? side : me, "补气 · " + i.name, i.slot);
  };
  const remedy = revive => {
    const key = revive ? "reviveItem" : "hpItem";
    if (!p[key]) return false;
    const t = revive ? stwTarget(c, p.targets[key], -1) : healing(key);
    if (t < 0) return false;
    // Use the server's effect type to avoid spending non-recovery / quest items.
    const i = items.find(i => revive ? i.battleRecovery === "revive" && i.target === 101 :
      i.battleRecovery === "hp" && !i.name.includes("阿布的水") &&
        (i.target % 100 === 1 || i.target % 100 === 2 || i.target % 100 === 0 && t === me));
    return i && send("item", i.target % 100 === 2 ? side : t, (revive ? "复活 · " : "补血 · ") + i.name, i.slot);
  };
  const restore = revive => {
    const key = revive ? "reviveSpirit" : "hpSpirit";
    if (!p[key] || !canCastInBattle(human)) return false;
    const t = revive ? stwTarget(c, p.targets[key], -1) : healing(key);
    if (t < 0) return false;
    const i = revive ? spells.find(i => ["MAGIC_Ressurect", "MAGIC_ResAndDef"].includes(i.magicFunc)) :
      spells.find(i => i.magic === p.spirit && recoverySpells.has(i.magicFunc));
    if (!canPay(i)) return revive && i && mp(i.magicMp);
    const type = i.magicTarget;
    if (type === 0 && t !== me || type === 6 && t === me || type === 7 && (t === me || t === pet)) return false;
    return send("magic", type === 2 ? side : type === 8 ? (t < 10 ? 20 : 21) : t, i.magic, i.slot);
  };

  const skills = c.pet?.skills?.filter(i => i.field !== 2) ?? [];
  const skill = id => skills.find(i => i.id === id);
  const livePet = active?.hp > 0 && c.pet;
  const capture = c.assist?.capture;
  const simple = !c.assist?.managed && !c.noEscape && s.capture && c.capturePlace && c.captureSpace;
  const hunting = capture || simple;
  const enemies = [...c.fighters.values()].filter(x => !x.gone && x.hp > 0 && (x.slot < 10) !== (me < 10));
  const caught = c.assist?.caught;
  const quarry = hunting && enemies.find(x => !x.captureDenied && (capture ?
    capture.attempts < 8 && x.name === capture.name && x.level === capture.level : x.level === 1));
  const otherEnemy = capture?.taskID && quarry && enemies.find(x => x !== quarry);
  const mercy = livePet && canCastInBattle(active) && (!capture?.taskID || c.pet.loyalty >= 80) &&
    skills.find(i => i.func === "PETSKILL_ShowMercy");
  const soften = capture && quarry && mercy && quarry.hp > 1 && quarry.hp * 100 > quarry.maxHp * capture.hp;
  function fixed(key) {
    const action = s[key];
    if (!action || action.kind === "auto" || !stwGate(c, p[key + "Count"], p[key + "Level"])) return false;
    if (action.kind === "guard") return send("guard", -1, "防御");
    if (action.kind === "attack") return send("attack", attack(), "普通攻击");
    if (action.kind !== "magic") {
      reasons.push("不支持的人物行动");
      return false;
    }
    const i = spells.find(i => i.magic === action.name);
    if (!canPay(i)) {
      reasons.push("人物精灵不可用或气力不足");
      return false;
    }
    const table = p.targets[key];
    const selected = table ? stwTarget(c, table, 101) : null;
    let t = magicTargetSlot(i.magicTarget, action.target, me, pet, !!livePet, side, other, attack);
    if (table && [1, 6, 7, 9].includes(i.magicTarget)) t = selected;
    if (table && i.magicTarget === 8) t = selected < 10 ? 20 : 21;
    if (selected === -1 || t < 0 || i.magicTarget === 9 && (t < 10) === (me < 10) ||
        i.magicTarget === 6 && t === me || i.magicTarget === 7 && (t === me || t === pet)) {
      reasons.push("人物指定的目标已失效");
      return false;
    }
    return send("magic", t, i.magic, i.slot);
  }

  // STW 189-1462 / 1466 / 1463. Only a live enemy can satisfy a list.
  // Survivor checks use this turn's snapshot, the lock alone lasts all fight.
  function retreat() {
    if (c.noEscape) return false;
    const rule = !hunting && c.assist?.stwRetreat;
    const leave = reason => {
      if (reason) reasons.push(reason);
      return send("escape", -1, "撤退");
    };
    if (rule) {
      const { state, lock } = rule;
      const key = JSON.stringify(lock);
      if (c.first || state.lock !== key) {
        state.lock = key;
        state.found = false;
      }
      if (lock.length && !state.found) {
        state.found = enemies.some(x => lock.includes(x.name));
        if (!state.found) return leave("未遇到锁定目标");
      }
    }
    if (c.assist?.flee || caught) return leave();
    if (!rule) return false;
    if (enemies.some(x => rule.avoid.includes(x.name))) return leave("遇到指定敌人");
    if (rule.unmounted && human.rideHp === 0) return leave("当前未乘骑");
    return false;
  }
  function timedItem() {
    if (hunting || !c.assist?.timed) return false;
    for (const key of ["exp", "water"]) {
      const guard = c.assist.timed[key];
      if (!guard) continue;
      const it = items.find(i => i.guard === guard && (key !== "water" || i.pile === 1));
      if (!it) continue;
      out.timed = { key, guard, name: it.name };
      return send("item", me, "定时 · " + it.name, it.slot);
    }
    return false;
  }
  function chooseHuman() {
    if (human.hp <= 0 || timedItem() || retreat()) return;
    // #189-1017. Only the submitter consumes the request, never a preview.
    const swap = c.assist?.swap;
    if (swap) {
      const reason = swap.reason || (hunting ? "抓宠中保留原战宠" : "");
      if (!reason) {
        out.swap = swap.request;
        return send("pet", -1, "换战宠 · " + out.swap.name, out.swap.slot);
      }
      out.skippedSwap = { request: swap.request, reason };
      reasons.push(reason);
    }
    // Keep an existing capture task's target safe even if a preset opens with an attack.
    if (!capture && !quarry && c.first && fixed("first")) return;
    if (mp(p.mp) || remedy(true) || restore(true) || remedy(false) || restore(false)) return;
    if (otherEnemy) return send("attack", otherEnemy.slot, "先清理其他野怪");
    if (soften) return send("guard", -1, "等待战宠削弱目标");
    if (quarry) return send("capture", quarry.slot, "抓宠 · " + quarry.name);
    if (capture && !c.noEscape) return send("escape", -1, "没有符合条件的目标，撤退");
    if (!fixed("then")) send("attack", attack(), "普通攻击");
  }
  function use(sk, t) {
    if (!sk || t < 0) return false;
    out.pet = [sk.slot ?? 0, t];
    out.petLabel = sk.name || "战宠技能";
    return true;
  }
  function petFixed(key) {
    const a = s[key];
    if (!a || a.kind === "auto" || !stwGate(c, p[key + "Count"])) return false;
    const sk = a.kind === "attack" ? skill(1) : a.kind === "guard" ? skill(2) : skills.find(i => i.name === a.name);
    if (sk && use(sk, petTargetSlot(sk.target, a.target, me, pet, side, other, attack))) return true;
    reasons.push(sk ? "战宠指定的目标已失效" : "战宠技能不可用");
    return false;
  }
  function choosePet() {
    if (!livePet || out.kind === "escape" || out.kind === "pet") return;
    if ([602, 573].includes(p.petHeal)) {
      const sk = skill(p.petHeal);
      const target = healing("petHeal");
      if (target >= 0) {
        if (!sk) reasons.push("当前战宠没有指定的补血技能");
        else if (!canCastInBattle(active)) reasons.push("战宠当前不能施放补血技能");
        else if (sk.id === 573 && active.hp * 5 <= active.maxHp) reasons.push("救援需要战宠体力高于 20%");
        else return use(sk, sk.id === 602 ? side : target);
      }
    }
    if (quarry) {
      if (otherEnemy && capture.taskID !== "quest:ranch-blue" && out.kind === "attack" && use(skill(1), otherEnemy.slot)) return;
      if (mercy && (out.kind === "capture" || soften && out.kind === "guard")) return use(mercy, quarry.slot);
      return use(skill(2), pet);
    }
    if (c.first && petFixed("petFirst") || petFixed("petThen")) return;
    const base = skills.find(i => (i.slot ?? 0) === 0);
    // A missing heal must never implicitly sacrifice HP through slot zero.
    if (base && base.id !== 573) use(base, petTargetSlot(base.target, "auto", me, pet, side, other, attack));
  }
  chooseHuman();
  choosePet();
  if (reasons.length) out.tacticFallback = [reasons.join("、") + " → " + [out.label, out.petLabel].filter(Boolean).join(" · ")];
  return out;
}
