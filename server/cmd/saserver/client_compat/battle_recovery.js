const cannotCast = new Set([2, 3, 4, 6, 9, 10]);
const recoverySpells = new Set(["MAGIC_Recovery", "MAGIC_OtherRecovery"]);

function petRecoveryAmount(skill) {
  if (skill.field === 2 || skill.func !== "PETSKILL_SetMagicPet" || skill.target !== 2) return 0;
  const [, amount, effect] = (skill.option ?? "").split("|");
  return effect?.trim() === "HP" ? Math.max(0, Number.parseInt(amount, 10) || 0) : 0;
}

export function petRecovery(pet, fighter, needs) {
  if (!pet || !fighter || fighter.hp <= 0 || cannotCast.has(fighter.status) || !needs.length) return null;
  const deficit = Math.max(...needs.map(({ deficit }) => deficit));
  const skills = pet.skills.map((skill) => ({ skill, amount: petRecoveryAmount(skill) })).filter(({ amount }) => amount > 0);
  return bestAmount(skills, deficit) ?? null;
}

export function canCastInBattle(fighter) {
  return !cannotCast.has(fighter.status);
}

export function usableRecoverySpells(inventory) {
  return inventory.filter((item) => item.slot < 9 && item.magicField !== 2 && recoverySpells.has(item.magicFunc));
}

function recoveryItems(items, kind) {
  return items.filter((item) => item.field !== 2 && item.battleRecovery === kind);
}

function bestAmount(options, deficit) {
  const sorted = [...options].sort((a, b) => a.amount - b.amount);
  return sorted.find(({ amount }) => amount >= deficit) ?? sorted.at(-1);
}

function spellAmount(item) {
  return Number.parseInt(item.magicOption, 10) || 0;
}

export function playerRecovery(spells, items, needs, me, side) {
  const first = needs[0];
  if (!first) return null;
  const target = first.x.slot;
  const hpSpells = usableRecoverySpells(spells);
  const hpItems = recoveryItems(items, "hp");
  const spell = (item, to) => ({ item, target: to, kind: "magic", name: item.magic, amount: spellAmount(item) });
  const medicine = (item, to) => ({ item, target: to, kind: "item", name: item.name,
    amount: item.battleRecoveryAmount === -1 ? Infinity : item.battleRecoveryAmount });
  const single = [
    ...hpSpells.filter(({ magicTarget }) => magicTarget === 1 || magicTarget === 0 && target === me ||
      magicTarget === 6 && target !== me || magicTarget === 7 && target !== me && target !== me + 5)
      .map((item) => spell(item, target)),
    ...hpItems.filter((item) => item.target % 100 === 1 || item.target % 100 === 0 && target === me)
      .map((item) => medicine(item, target)),
  ].filter(({ amount }) => amount > 0);
  const group = [
    ...hpSpells.filter(({ magicTarget }) => magicTarget === 2 || magicTarget === 8).map((item) => spell(item, side)),
    ...hpItems.filter((item) => item.target % 100 === 2).map((item) => medicine(item, side)),
  ].filter(({ amount }) => amount > 0);
  const groupOption = bestAmount(group, Math.max(...needs.map(({ deficit }) => deficit)));
  const singleOption = bestAmount(single, first.deficit);
  if (needs.length > 1 && groupOption &&
      (!singleOption || groupOption.amount >= Math.min(first.deficit, singleOption.amount))) return groupOption;
  return singleOption ?? groupOption ?? null;
}

export function mpRecovery(items, me, side, deficit) {
  const candidate = (item, target) => ({ item, target, amount: item.battleRecoveryAmount === 1 ? Infinity : item.battleRecoveryAmount });
  return bestAmount(recoveryItems(items, "mp").flatMap((item) => {
    switch (item.target % 100) {
      case 0: case 1: return [candidate(item, me)];
      case 2: return [candidate(item, side)];
      default: return [];
    }
  }).filter(({ amount }) => amount > 0), deficit);
}

// STW #130-1087. The level supplied by the panel is already in levels.
// Fallen opponents count for the maximum level, but not for headcount.
export function stwGate(c, count = 0, level = 0) {
  if (!Number.isInteger(count) || count < 0 || count > 20 ||
      !Number.isInteger(level) || level < 0 || level > 200) return false;
  let alive = 0, highest = 0;
  const base = c.me < 10 ? 10 : 0;
  for (let i = base; i < base + 10; i++) {
    const x = c.fighters.get(i);
    if (!x || x.gone) continue;
    if (x.hp > 0) alive++;
    highest = Math.max(highest, x.level ?? 0);
  }
  return highest >= level && (count <= 10 ? alive >= count : alive < count - 10);
}

const stwForward = [9, 7, 5, 6, 8, 4, 2, 0, 1, 3];
const stwReverse = [8, 6, 5, 7, 9, 3, 1, 0, 2, 4];

// STW 40EB20. Keep the position order for level ties. Only the ordinary
// attack selector falls back to the first live enemy on a name miss.
export function stwEnemy(c, order = "default", names = []) {
  // 40EB98, 40EC7D, 40EDFF: the first line can replace the entire
  // attack list with an ordering rule. An explicit web order still wins.
  if (order === "default") {
    if (names[0] === "位置从下往上") order = "reverse";
    else if (names[0] === "等级从高到低") order = "high";
    else if (names[0] === "等级从低到高") order = "low";
  }
  const base = c.me < 10 ? 10 : 0;
  const slots = (order === "reverse" ? stwReverse : stwForward)
    .map(i => base + i).filter(i => {
      const x = c.fighters.get(i);
      return x && !x.gone && x.hp > 0;
    });
  if (order === "high" || order === "low") {
    const sign = order === "high" ? -1 : 1;
    slots.sort((a, b) => sign * (c.fighters.get(a).level - c.fighters.get(b).level));
  } else if (order === "default") {
    for (const name of names) {
      if (!name) continue;
      const slot = slots.find(i => c.fighters.get(i).name === name);
      if (slot !== undefined) return slot;
    }
  }
  return slots[0] ?? -1;
}

// STW #151. A missing target leaves this action to the caller. Only fixed
// slots are absolute; the two teams swap sides in the web client.
export function stwTarget(c, config, hp, petHP = hp) {
  if (!config) return -1;
  const base = c.me < 10 ? 0 : 10;
  // 40D9E2, 40DB20, 40DC3C: the first threshold selects revival
  // for the entire table. The second is only a living pet's HP line.
  const revive = hp === -1;
  const match = (x, limit) => x && !x.gone && (revive ? x.hp === 0 :
    x.hp > 0 && (limit === 101 || x.hp * 100 < x.maxHp * limit));
  const mount = x => !revive && x && !x.gone && x.hp > 0 && x.rideHp > 0 &&
    x.rideHp * 100 < x.rideMaxHp * petHP;
  const own = c.fighters.get(c.me);
  if (config.self && match(own, hp)) return c.me;
  if (config.pet) {
    if (match(c.fighters.get(c.me + 5), petHP)) return c.me + 5;
    if (mount(own)) return c.me;
  }
  if (config.any) {
    for (let slot = base; slot < base + 10; slot++) {
      const x = c.fighters.get(slot);
      if (match(x, hp) || mount(x)) return slot;
    }
  }
  if (config.enemy) {
    for (const i of stwForward) {
      const slot = 10 - base + i;
      // 40DD76–40DDAE checks the attached mount before the next slot.
      const x = c.fighters.get(slot);
      if (match(x, hp) || mount(x)) return slot;
    }
  }
  if (config.slots?.length) {
    for (let slot = 0; slot < 20; slot++) {
      if (!config.slots.includes(slot)) continue;
      const x = c.fighters.get(slot);
      if (match(x, hp) || mount(x)) return slot;
    }
  }
  for (const entry of config.team?.slice(0, 5) ?? []) {
    if (!entry?.name) continue;
    for (let slot = base; slot < base + 5; slot++) {
      const x = c.fighters.get(slot);
      // STW compares the length of the battle name, in this direction.
      if (!x?.name || x.gone || !entry.name.startsWith(x.name)) continue;
      if (entry.player && match(x, hp)) return slot;
      if (entry.pet && match(c.fighters.get(slot + 5), petHP)) return slot + 5;
      if (entry.pet && mount(x)) return slot;
    }
  }
  return -1;
}
