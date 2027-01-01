function useFieldItem(slot, target, expected, assistPanel = false) {
  const item = inventory.items.find(i => i.slot === slot);
  // #131 care binds more after the item guard (:egg:, :mp:, :meat:) and the
  // server checks it. Comparing the whole text here dropped those silently.
  if (expected && item?.guard !== (item?.necklace ? expected : expected.split(":")[0])) return;
  if (!item?.necklace) {
    app.net?.send({ t: "ItemUse", slot, target, guard: expected });
    return;
  }
  const pet = pets?.pets.find(p => p.slot + 1 === target);
  const token = target === 0 ? "self" : pet?.feedGuard;
  if (!token || !item.guard || !item.necklaceId) return;
  const { guard: identity, necklaceId, pile } = item;
  const guard = [identity, necklaceId, pile, token].join(":");
  const send = () => {
    const current = inventory.items.find(i => i.slot === slot);
    const selected = pets?.pets.find(p => p.slot + 1 === target);
    if (!current || current.guard !== identity || current.necklaceId !== necklaceId || current.pile !== pile ||
        (target !== 0 && selected?.feedGuard !== token)) {
      app.message("项链或目标已变化，请重新选择。");
      return;
    }
    app.net?.send({ t: "ItemUse", slot, target, guard });
  };
  let warning = "";
  if (!pet?.marefia) warning = "非MM，无增长";
  else if (pet.level >= 74) warning = "已达74级，无增长";
  else {
    const mods = item.necklace;
    const delta = mods.map((mod, i) => {
      const old = pet.ext.alloc[i];
      return Math.min(50, Math.max(0, old + mod)) - old;
    });
    if (delta.some(x => x < 0)) warning = "成长会降低";
    else if (!delta.some(x => x > 0)) warning = "成长不会增加";
    else if (delta.some((x, i) => x < mods[i])) warning = "部分已满";
  }
  if (!warning) return send();
  const text = warning + "，仍消耗？";
  if (assistPanel) {
    if (window.confirm(text)) send();
  } else app.confirm(text, yes => { if (yes) send(); });
}
