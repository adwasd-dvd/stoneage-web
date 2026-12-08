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
