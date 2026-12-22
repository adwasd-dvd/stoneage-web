package main

import (
	"bytes"
	_ "embed"
)

//go:embed client_compat/battle_recovery.js
var clientBaseRecovery []byte

//go:embed client_compat/stw_battle.js
var clientStwBattle []byte

var clientBattleRecovery = bytes.Join([][]byte{clientBaseRecovery, clientStwBattle}, []byte("\n"))

func patchBattleRecovery(smart []byte) []byte {
	updated := replaceClientScript(smart,
		`items.find((x) => x.memo.includes("气绝回复"))`,
		`items.find((x) => x.battleRecovery === "revive" && x.field !== 2 && x.target === 101)`,
		`const DISABLED = new Set`, `import { stwChoose, canCastInBattle, mpRecovery, petRecovery, playerRecovery, usableRecoverySpells } from "./battle_recovery.js";

const DISABLED = new Set`,
		`  const spells = c.inv.filter((it) => it.magic && it.magicField !== 2 && Math.floor(it.magicMp * 80 / 100) <= meF.mp); // 光精 MP 八折（同原版的 AI）`,
		`  const canCast = canCastInBattle(meF);
  const spells = canCast ? c.inv.filter((it) => it.slot < 9 && it.magic && it.magicField !== 2 && it.magicMp <= meF.mp) : [];
  const petHealing = petRecovery(c.pet, f(pet), needs);`)
	updated = replaceRecoverySection(updated, "/** 说明里\"回复\"", "// ---------------- 学习", "")
	updated = replaceRecoverySection(updated, "  // 补血\n", "  // 复活\n", `  // Use the pet's group heal before spending the player's MP or items on the same injuries.
  const needsPlayer = (c.pet?.loyalty ?? 0) >= 80 && petHealing
    ? needs.filter(({ lethal, deficit }) => lethal || deficit > petHealing.amount)
    : needs;
  if (!done && needsPlayer.length) {
    const heal = playerRecovery(spells, items, needsPlayer, me, side);
    if (heal) {
      const label = heal.target === side ? "全体补血" : "补血：" + f(heal.target)?.name;
      send(heal.kind, heal.target, heal.item.slot, label + "（" + heal.name + "）");
    } else if (!petHealing) {
      out.chat.push("智能战斗：有队友需要补血，当前没有可用的治疗技能、精灵或道具");
    }
  }

`)
	return replaceRecoverySection(updated, "  // 补气：", "  // 进攻的候选：", `  // Restore MP only if it unlocks a usable healing spell.
  if (!done && canCast) {
    const cheapest = Math.min(...usableRecoverySpells(c.inv).map((item) => item.magicMp));
    if (Number.isFinite(cheapest) && meF.mp < cheapest) {
      const restore = mpRecovery(items, me, side, cheapest - meF.mp);
      if (restore) send("item", restore.target, restore.item.slot, "补气：" + restore.item.name);
    }
  }

`)
}

func replaceRecoverySection(src []byte, from, to, replacement string) []byte {
	start := bytes.Index(src, []byte(from))
	end := bytes.Index(src, []byte(to))
	if start < 0 || end <= start {
		return nil
	}
	return bytes.Replace(src, src[start:end], []byte(replacement), 1)
}
