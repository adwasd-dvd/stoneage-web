// Web inventory uses absolute slots: equipment 0..8, then three pages of 15.
export const stwBagSize = 45;
export function stwBagSlot(slot) {
  return Number.isInteger(slot) && slot >= 9 && slot < 9 + stwBagSize;
}

function stwBattleSlot(i) {
  return stwBagSlot(i.slot) && i.field !== 2 &&
    (i.pile == null || i.pile > 0);
}

// Shared by the #135 inventory watch and the #130 command picker. An item
// needs a compatible server effect / target, then the server's ordinary stock
// mark for HP or the STW text match for the rest.
// The watch asks about stock for any valid recipient, before choosing one.
export function stwBattleMedicine(i, kind, self = true) {
  const target = i.target === undefined ? 0 : i.target; // proto omits self (0)
  if (!stwBattleSlot(i) || i.usable === false || !Number.isInteger(target) || target < 0 ||
      i.battleRecovery !== (kind === "costMP" ? "mp" : kind)) return false;
  const name = i.name ?? "", text = i.memo ?? "";
  if (i.guard && (!i.instance || !i.pile)) return false;
  if (kind === "revive") return i.target === 101 && name.includes("复活药");
  // ITEM_useRecovery: HP -1 and MP 1 mean full recovery. Zero may be
  // omitted on the wire. Older snapshots have no inventory guard.
  const amount = i.battleRecoveryAmount;
  if ((i.guard || amount != null) && !(amount > 0 || kind === "hp" && amount === -1)) return false;
  const type = target % 100;
  if (![0, 1, 2].includes(type)) return false;
  if (kind === "hp") {
    // The server marks ordinary recovery stock with 512. Its battle effect is
    // checked above, so a short memo such as 耐 20 still counts and a long one
    // proves nothing. Older snapshots carry no guard and no mark.
    const ordinary = i.guard ? i.flags & 512 : text.includes("耐久力");
    return (type !== 0 || self) && !!ordinary && !name.includes("阿布的水");
  }
  // #1097 40D4D9–40D545 uses exact names only for the cost-based second pass.
  if (kind === "costMP") return name === "气力回复药" || name === "阿布的水";
  return kind === "mp" && (name.includes("阿布的水") || text.includes("气力") && text.includes("回复"));
}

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
  const spells = inv.filter(i => i.slot >= 0 && i.slot < 9 && i.magic && i.magicField !== 2);
  const canPay = i => i && canCastInBattle(human) && i.magicMp <= human.mp;
  const healer = spells.find(i => i.magic === p.spirit && recoverySpells.has(i.magicFunc) &&
    (!p.spiritSlot || i.slot + 1 === p.spiritSlot));
  const unit = slot => slot === me ? "自己" : slot === pet ? "战宠" : fighter(slot)?.name || "位置 " + slot;
  const supplies = (i, target, label) => {
    if (i.guard) out.doseGuard = [i.guard, i.instance, i.pile].join(":");
    return send("item", target, label + " · " + i.name + "（第 " + (i.slot - 8) +
      " 格）→ " + (target === side ? "我方全体" : unit(target)), i.slot);
  };
  const healing = key => {
    const cfg = p.targets[key];
    const near = (info, hp, max) => info?.nextExp > 0 && info.nextExp >= info.exp &&
      info.nextExp - info.exp < p.nearLevel && hp > 0 && hp < max;
    if (p.nearBattle && active && near(c.pet, active.hp, active.maxHp)) return pet;
    if (p.nearRide && near(c.stwRide, human.rideHp, human.rideMaxHp)) return me;
    return stwTarget(c, cfg, cfg.hp, cfg.petHP);
  };
  const hasRoom = !(human.maxMp > 0 && human.mp >= human.maxMp);
  const mp = (limit, forSpell = false) => {
    if (!p.mpItem || !hasRoom || !(human.mp < limit)) return false;
    const i = inv.find(i => stwBattleMedicine(i, forSpell ? "costMP" : "mp"));
    if (i) return supplies(i, i.target % 100 === 2 ? side : me, forSpell ? "按耗气补药" : "补气");
    reasons.push(forSpell ? "施法需要 " + limit + " 气，背包 45 格没有可用的气力回复药或阿布的水" :
      "气力低于 " + limit + "，背包 45 格没有可用补气药");
    return false;
  };
  const remedy = revive => {
    const key = revive ? "reviveItem" : "hpItem";
    if (!p[key]) return false;
    const t = revive ? stwTarget(c, p.targets[key], -1) : healing(key);
    if (t < 0) return false;
    const i = inv.find(i => stwBattleMedicine(i, revive ? "revive" : "hp", t === me));
    if (i) return supplies(i, i.target % 100 === 2 ? side : t, revive ? "复活" : "补血");
    reasons.push(revive ? "倒地目标无可用复活药" : "已到血线，无可用补血药");
    return false;
  };
  const restore = revive => {
    const key = revive ? "reviveSpirit" : "hpSpirit";
    if (!p[key] || !canCastInBattle(human)) return false;
    const t = revive ? stwTarget(c, p.targets[key], -1) : healing(key);
    if (t < 0) return false;
    // #1095 40E491 checks the name and description in J0..J4. A costly first match
    // re-enters MP recovery once, without skipping to a cheaper spell.
    const i = revive ? spells.find(i => i.slot < 5 &&
      ["MAGIC_Ressurect", "MAGIC_ResAndDef"].includes(i.magicFunc) &&
      (i.magic.includes("复活") || i.magicMemo?.includes("复活"))) : healer;
    if (!canPay(i)) {
      if (i) reasons.push(i.magic + "气力不足");
      else if (revive || p.spirit) reasons.push(revive ? "未装备复活精灵" : "未装备指定补血精灵");
      // STW #130-1095 re-enters #1569, then #1097 with a temporary
      // absolute MP threshold. Never rewrite the stored threshold.
      return revive && i && replenish(i.magicMp);
    }
    const type = i.magicTarget;
    if (type === 0 && t !== me || type === 6 && t === me || type === 7 && (t === me || t === pet)) {
      reasons.push(i.magic + "不能用于" + unit(t));
      return false;
    }
    return send("magic", type === 2 ? side : type === 8 ? (t < 10 ? 20 : 21) : t, i.magic, i.slot);
  };

  // #1102 40E910 checks the deployed pet record, then the first matching
  // skill in slot order. Sorting the filtered copy leaves the snapshot intact.
  const skills = c.pet?.skills?.filter(i => i.field !== 2)
    .sort((a, b) => (a.slot ?? 0) - (b.slot ?? 0)) ?? [];
  const skill = id => skills.find(i => i.id === id);
  const livePet = active?.hp > 0 && c.pet;
  const capture = c.assist?.capture;
  // The host only supplies a list for free encounters and manual training.
  // A task, a travel step and the dedicated single-pet run own their commands.
  const hunt = !capture && c.assist?.wild && !c.noEscape && c.assist.hunt;
  const hunting = capture || hunt;
  const enemies = [...c.fighters.values()].filter(x => !x.gone && x.hp > 0 && (x.slot < 10) !== (me < 10));
  const caught = c.assist?.caught;
  let quarry, otherEnemy, spellCandidates;
  const allies = () => [...c.fighters.values()].some(x => x.hp > 0 && !x.gone &&
    (x.slot < 10) === (me < 10) && x.slot !== me && x.slot !== pet);
  if (hunt) {
    if (c.captureSpace && c.capturePlace && (c.assist.huntAttempts ?? 0) < 8) {
      // #133-1371/1103/1102. An injured pet is judged by its maximum
      // HP. Never exempt an ineligible first entry by falling back to
      // the legacy level-one catch preference.
      const locked = hunt.lockNames !== false;
      const matches = x => (!hunt.level || x.level === hunt.level) &&
        (!hunt.minHP || x.maxHp > hunt.minHP) && (!locked || hunt.names.includes(x.name));
      const candidates = enemies.filter(x => !x.captureDenied && matches(x));
      const rank = x => locked && !hunt.bySlot ? hunt.names.indexOf(x.name) : 0;
      quarry = candidates.sort((a, b) => rank(a) - rank(b) || a.slot - b.slot)[0];
      // #133 has one name in STW. With web list priority, exhaust the
      // highest-priority species first. Slot order treats all names equally.
      if (quarry && hunt.player === "spirit") {
        spellCandidates = candidates.filter(x => rank(x) === rank(quarry));
      }
      if (quarry && hunt.clearOthers) {
        // A ranged weapon can hit a whole row. A second attack or a
        // teammate killing our target can trigger BATTLE_TargetAdjust.
        const safe = enemies.filter(x => !matches(x));
        if (safe.length && (allies() || human.ranged || human.status === 6)) {
          reasons.push("组队、远程或混乱时跳过清怪");
        } else if (safe.length) {
          const foes = new Map(safe.map(x => [x.slot, x]));
          otherEnemy = foes.get(stwEnemy({ me, fighters: foes }, p.order, p.names));
        }
      }
    }
  } else if (capture) {
    quarry = enemies.find(x => !x.captureDenied && capture.attempts < 8 &&
      x.name === capture.name && x.level === capture.level);
    if (capture?.taskID && quarry) otherEnemy = enemies.find(x => x !== quarry);
  }
  const leaveHunt = hunt && !quarry && (c.captureSpace ? hunt.miss : hunt.full);
  const mercy = (!hunt || hunt.pet === "mercy") && livePet && canCastInBattle(active) &&
    (!(capture?.taskID || hunt) || c.pet.loyalty >= 80) &&
    skills.find(i => i.func === "PETSKILL_ShowMercy");
  // STW #133-1372 compares the actual HP ratio. 91/200 is above
  // 45%, even though a whole-number progress display would say 45.
  const aboveLine = x => x.hp > 1 && x.maxHp > 0 && x.hp * 100 > x.maxHp * (hunt?.hp ?? capture?.hp);
  const above = quarry && aboveLine(quarry);
  const soften = above && mercy && (!hunt || hunt.player === "soften");
  const huntSkill = hunt?.pet === "skill" && skills.find(i => i.id === hunt.skill && i.func === hunt.skillFunc &&
    [1,6,7].includes(i.target) && ["PETSKILL_NormalAttack","PETSKILL_StatusChange",
      "PETSKILL_Weaken","PETSKILL_Nocast","PETSKILL_Barrier","PETSKILL_AttackMagic"].includes(i.func));
  let petWeakening = false, mercyTurn = false;
  function weaken() {
    if (!above || !hunt || hunt.player === "direct") return false;
    if (soften) {
      mercyTurn = true;
      return send("guard", -1, "等待战宠削弱目标");
    }
    if (hunt.player === "soften" && hunt.pet !== "skill") return false;
    // Extra attacks are explicit. Do not replace lost spells/skills with
    // an unrequested hit, nor hit an adjacent quarry after retargeting.
    if (allies() || human.ranged || human.status === 6 || active?.status === 6) {
      reasons.push("组队、远程或混乱，跳过攻击削弱");
      return false;
    }
    if (hunt.player === "attack") return send("attack", quarry.slot, "普攻削弱 · " + quarry.name);
    if (hunt.player === "spirit") {
      const i = spells.find(i => i.slot === hunt.spell?.slot && i.magic === hunt.spell.name &&
        i.magicFunc === "MAGIC_AttMagic" && !i.magicDead && [1,9].includes(i.magicTarget));
      if (canPay(i)) {
        // 40D80E..40D8CE: only the spell path rotates, and only when
        // the first match is above the line. 40D670 returns the last
        // match if the requested ordinal exceeds the candidate count.
        const free = c.freePetSlots;
        if (Number.isInteger(free) && free > 0 && free <= 5) {
          const previous = hunt.spellIndex ?? 0;
          out.huntIndex = previous >= free ? 1 : previous + 1;
          quarry = spellCandidates[Math.min(out.huntIndex, spellCandidates.length) - 1];
          // The common capture branch will use this same slot and guard.
          if (!aboveLine(quarry)) return false;
        }
        return send("magic", quarry.slot, i.magic + "削弱 · " + quarry.name, i.slot);
      }
      reasons.push("削弱精灵不可用或气力不足");
    } else if (hunt.player === "soften" && hunt.pet === "skill") {
      if (huntSkill && livePet && c.pet.loyalty >= 80 && !active.ranged && canCastInBattle(active)) {
        petWeakening = true;
        return send("guard", -1, "等待战宠使用" + huntSkill.name);
      }
      reasons.push("战宠无法执行指定削弱动作");
    }
    return false;
  }
  const profession = name => c.professionSkills?.find(i => i.name === name);
  const gate = key => stwGate(c, p[key + "Count"], p[key + "Level"]);
  // Blood conversion, then absolute MP, then the selected skill(s). Do not
  // copy the original client's inconsistent table offsets into web data.
  function replenish(absolute = p.mp) {
    if (hasRoom && Number.isInteger(p.bloodMP) && p.bloodMP > human.mp && human.hp > 40) {
      const blood = profession("嗜血成性");
      if (blood?.selfTarget && !blood.mp && canCastInBattle(human)) {
        return send("profession", me, "嗜血成性 · 耐力换气", blood.slot ?? 0);
      }
      reasons.push("嗜血成性不可用");
    }
    if (mp(absolute)) return true;
    let limit = 0;
    if (p.reserveMP === true && p.mpItem && canCastInBattle(human)) {
      for (const key of c.first ? ["first", "then"] : ["then"]) {
        if (!gate(key)) continue;
        const override = p[key + "Profession"];
        const cost = override ? profession(override)?.mp : s[key]?.kind === "magic"
          ? spells.find(i => i.magic === s[key].name)?.magicMp : 0;
        limit = Math.max(limit, cost ?? 0);
      }
      if (p.hpSpirit && p.spirit) {
        limit = Math.max(limit, healer?.magicMp ?? 0);
      }
    }
    return limit > 0 && mp(limit, true);
  }

  function special(key, name) {
    if (name === "#escape") {
      if (c.assist?.wild && !c.assist.managed && !c.noEscape && !hunting) return send("escape", -1, "指定行动 · 撤退");
      reasons.push("本场不执行指定撤退");
      return false;
    }
    const sk = profession(name);
    if (!sk || !canCastInBattle(human) || (sk.mp ?? 0) > human.mp) {
      reasons.push("职业技能不可用或气力不足");
      return false;
    }
    const table = p.targets[key];
    const pick = table ? stwTarget(c, table, 101) : null;
    // Same target encoding as BattleScreen.chooseTarget. Do not repurpose
    // an expired fixed target or direct an offensive skill at an ally.
    const enemy = pick ?? attack();
    const foe = (enemy < 10) !== (me < 10);
    let t = -1;
    if (sk.selfTarget) t = me;
    else if (sk.targetMode === 2) t = side;
    else if (sk.targetMode === 3) t = other;
    else if (sk.targetMode === 1) t = pick ?? me;
    else if (sk.targetMode === 12) {
      // 激怒宠物 / 遗忘 are hostile. A wild monster in a front slot
      // isn't a deployed pet, nor is our own pet a safe default.
      if (foe && fighter(enemy)?.pet && fighter(enemy).hp > 0) t = enemy;
    } else if (foe) t = sk.targetMode === 10 ? [26, 25, 23, 24][Math.floor(enemy / 5)] : enemy;
    if (pick === -1 || !(t >= 0) || sk.name === "嗜血成性" && human.hp <= 40) {
      reasons.push("职业技能目标或耐力不合要求");
      return false;
    }
    return send("profession", t, sk.name, sk.slot ?? 0);
  }
  function fixed(key, protect = false) {
    const action = s[key];
    const override = p[key + "Profession"];
    if (!override && (!action || action.kind === "auto")) return false;
    if (!gate(key)) {
      reasons.push((key === "first" ? "首动" : "通常行动") + "人数或等级未达标");
      return false;
    }
    if (protect && (override || !["guard", "magic"].includes(action.kind))) return false;
    if (override) return special(key, override);
    if (action.kind === "guard") return send("guard", -1, "防御");
    if (action.kind === "attack") return send("attack", attack(), "普通攻击");
    if (action.kind !== "magic") {
      reasons.push("不支持的人物行动");
      return false;
    }
    const i = spells.find(i => i.magic === action.name);
    if (protect && !recoverySpells.has(i?.magicFunc)) return false;
    if (!canPay(i)) {
      reasons.push("人物精灵不可用或气力不足");
      return false;
    }
    const table = p.targets[key];
    const selected = table ? stwTarget(c, table, 101) : null;
    let t = magicTargetSlot(i.magicTarget, action.target, me, pet, !!livePet, side, other, attack);
    if (table && [1, 6, 7, 9].includes(i.magicTarget)) t = selected;
    if (table && i.magicTarget === 8) t = selected < 10 ? 20 : 21;
    if (table && i.magicTarget === 10 && selected >= 0) {
      t = (selected < 10) === (me < 10) ? -1 : [26, 25, 23, 24][Math.floor(selected / 5)];
    }
    if (selected === -1 || t < 0 || i.magicTarget === 9 && (t < 10) === (me < 10) ||
        i.magicTarget === 6 && t === me || i.magicTarget === 7 && (t === me || t === pet)) {
      reasons.push("人物指定的目标已失效");
      return false;
    }
    if (protect && t !== side && !(t >= 0 && t < 20 && (t < 10) === (me < 10) && fighter(t)?.hp > 0)) return false;
    return send("magic", t, i.magic, i.slot);
  }

  // STW 189-1462 / 1466 / 1463. Only a live enemy can satisfy a list.
  // Survivor checks use this turn's snapshot, the lock alone lasts all fight.
  function retreat() {
    if (c.noEscape) return false;
    // #189 filters precede free #133 catches. Dedicated capture jobs and
    // the client's old single-level catch setting retain their own policy.
    const rule = !capture && c.assist?.stwRetreat;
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
    if (capture || !c.assist?.timed) return false;
    for (const key of ["exp", "water"]) {
      const guard = c.assist.timed[key];
      if (!guard) continue;
      const it = inv.find(i => stwBattleSlot(i) && i.guard === guard && (key !== "water" || i.pile === 1));
      if (!it) continue;
      out.timed = { key, guard, name: it.name };
      return send("item", me, "定时 · " + it.name, it.slot);
    }
    return false;
  }
  function chooseHuman() {
    if (human.hp <= 0) return;
    if (c.professionCharging) return send("none", -1, "职业技能蓄力中");
    if (timedItem() || retreat()) return;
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
    // Keep a target safe from an offensive opener, including the turn
    // on which the user has asked to leave. Recovery still precedes #133.
    if (!capture && c.first && fixed("first", !!(quarry || leaveHunt))) return;
    if (replenish() || remedy(true) || restore(true) || remedy(false) || restore(false)) return;
    if (hunt && !quarry) {
      const reason = !c.captureSpace ? "宠物栏已满" : c.assist.huntAttempts >= 8 ? "本场捕捉已达 8 次" : "没有可抓的名单目标";
      reasons.push(reason);
      if (leaveHunt) return send("escape", -1, "撤退");
    }
    if (otherEnemy) return send("attack", otherEnemy.slot, "先清理其他野怪");
    if (weaken()) return;
    if (quarry) {
      if (hunt && hunt.pet === "mercy" && !mercy) reasons.push("手下留情不可用或战宠忠诚低于 80");
      return send("capture", quarry.slot, "抓宠 · " + quarry.name);
    }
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
    if (!a || a.kind === "auto") return false;
    if (!stwGate(c, p[key + "Count"])) {
      reasons.push((key === "petFirst" ? "战宠首动" : "战宠通常行动") + "活敌数不足");
      return false;
    }
    const sk = a.kind === "attack" ? skill(1) : a.kind === "guard" ? skill(2) : skills.find(i => i.name === a.name);
    const target = sk ? petTargetSlot(sk.target, a.target, me, pet, side, other, attack) : -1;
    if (target === me && human.hp <= 0) {
      reasons.push("战宠指定的主人已倒地");
      return false;
    }
    if (sk && ![1, 2].includes(sk.id) && !canCastInBattle(active)) {
      reasons.push("战宠当前无法使用" + sk.name);
      return false;
    }
    if (sk && use(sk, target)) return true;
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
        else {
          if (out.kind === "guard" && (petWeakening || mercyTurn)) {
            out.label = "人物防御，战宠优先补血";
          }
          return use(sk, sk.id === 602 ? side : target);
        }
      }
    }
    if (leaveHunt) return use(skill(2), pet);
    if (quarry) {
      if (hunt && hunt.pet === "skip") return;
      if (petWeakening) return use(huntSkill, quarry.slot);
      if (otherEnemy && capture?.taskID && capture.taskID !== "quest:ranch-blue" &&
          out.kind === "attack" && use(skill(1), otherEnemy.slot)) return;
      if (mercy && (out.kind === "capture" || mercyTurn)) return use(mercy, quarry.slot);
      return use(skill(2), pet);
    }
    if (c.first && petFixed("petFirst") || petFixed("petThen")) return;
    const base = skills.find(i => (i.slot ?? 0) === 0);
    // A missing heal must never implicitly sacrifice HP through slot zero.
    const fallback = canCastInBattle(active) ? base : skill(1);
    if (fallback && fallback.id !== 573 &&
        use(fallback, petTargetSlot(fallback.target, "auto", me, pet, side, other, attack))) return;
    // Make a skipped command explicit, particularly after replacing a pet.
    if (reasons.length) out.petLabel = fallback?.id === 573 ? "首格救援，战宠跳过" : "战宠无可用动作";
  }
  chooseHuman();
  choosePet();
  if (reasons.length) out.tacticFallback = [reasons.join("、") + " → " + [out.label, out.petLabel].filter(Boolean).join(" · ")];
  return out;
}
