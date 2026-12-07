// Occupies the same right-hand rail as the existing battle menus.
export function professionMenu(battle, ui, FONT) {
  if (battle.professionSkills.length === 0) return false;
  const open = battle.professionPage !== null || battle.professionPick !== null;
  if (ui.text(684, 109, "职业技能", open ? "#ffdb83" : FONT.AQUA, "battle-profession")) {
    battle.offButtons();
    if (!open) battle.professionPage = 0;
  }
  if (battle.professionPick !== null) {
    const skill = battle.professionPick;
    battle.chooseTarget(skill.targetMode ?? 9, false, (target) => submitProfession(battle, skill, target), () => {
      battle.offButtons();
      battle.professionPage = skill.page;
    });
    return true;
  }
  if (battle.professionPage === null) return false;
  if (ui.mouse.rightClicked) {
    battle.offButtons();
    return true;
  }
  const x = 529, y = 132, perPage = 7;
  const rows = battle.professionSkills.slice(battle.professionPage * perPage, (battle.professionPage + 1) * perPage);
  const mp = battle.fighters.get(battle.me)?.mp ?? 0;
  const height = Math.ceil((rows.length * 26 + 82) / 48);
  ui.window(x, y, 4, height, "battle-profession-list");
  ui.text(x + 23, y + 19, "职业技能", "#ffdb83");
  ui.text(x + 170, y + 19, `气力 ${mp}`, FONT.WHITE);
  for (const [index, skill] of rows.entries()) {
    const slot = skill.slot ?? 0, cost = skill.mp ?? 0;
    const top = y + 49 + 26 * index;
    const color = cost <= mp ? FONT.WHITE : FONT.RED;
    const clicked = ui.text(x + 23, top, skill.name, color, `profession-pick-${slot}`);
    ui.text(x + 178, top, `${cost} 气`, color);
    if (ui.hovered(`profession-pick-${slot}`) && mp < cost) ui.bottomLine = "气力不足。";
    if (clicked && cost <= mp) {
      if (skill.selfTarget) {
        submitProfession(battle, skill, battle.me);
      } else {
        const page = battle.professionPage;
        battle.offButtons();
        battle.professionPick = { ...skill, page };
        battle.selecting = true;
      }
      return true;
    }
  }
  const footer = y + 50 + 26 * rows.length;
  if (battle.professionPage > 0 && ui.text(x + 23, footer, "上一页", FONT.YELLOW, "profession-prev")) {
    battle.professionPage--;
  }
  if ((battle.professionPage + 1) * perPage < battle.professionSkills.length &&
      ui.text(x + 113, footer, "下一页", FONT.YELLOW, "profession-next")) {
    battle.professionPage++;
  }
  return true;
}

export function submitProfession(battle, skill, target) {
  if (battle.sent) return;
  battle.sent = true;
  battle.offButtons();
  battle.lastButton = "profession";
  battle.host.send("profession", target, skill.slot ?? 0);
  battle.afterPlayer("profession");
}

export function syncProfessionBattleMP(battle, message) {
  battle.professionCharging = message.self?.professionCharging ?? false;
  battle.forgottenPetSkills = message.self?.petForgotten ?? 0;
  if (!message.self) return;
  battle.queue.push(battle.waitStep(1, () => {
    const self = battle.fighters.get(battle.me);
    if (self) self.mp = message.self.mp ?? 0;
  }));
}

export function professionFieldWindow(menu, FONT) {
  const { ui, host } = menu;
  const status = host.status;
  const skills = status?.professionFieldSkills ?? [];
  const height = 48 * Math.ceil((skills.length * 28 + 64) / 48);
  ui.window(4, 4, 5, height / 48, "st-profession-window");
  menu.rects.push([4, 4, 324, 4 + height]);
  ui.text(20, 20, "职业技能", FONT.YELLOW);
  if (ui.text(220, 20, "返回状态", FONT.AQUA, "st-profession-back")) {
    menu.statusPage = 0;
    host.uiSe(203);
    return;
  }
  for (const [i, skill] of skills.entries()) {
    const haveMP = (status.mp ?? 0) >= skill.mp;
    const id = `st-profession-use-${skill.slot}`;
    if (ui.text(20, 54 + i * 28, `${skill.name}　${skill.mp} 气力`, haveMP ? FONT.AQUA : FONT.WHITE, id) && haveMP) {
      host.professionFieldUse(skill.slot);
    }
    if (ui.hovered(id) && !haveMP) ui.bottomLine = "气力不足";
  }
}
