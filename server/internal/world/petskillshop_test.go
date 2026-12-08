package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestPetSkillShopFiltersAndSellsTheDisplayedRow(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "PetSkillShop", "psks_1003_18_13")
	enemySkill, special, attack := g.Battle.Skills[301], g.Battle.Skills[12], g.Battle.Skills[0]
	if enemySkill == nil || !enemySkill.Unlisted || special == nil || special.Unlisted || attack == nil {
		t.Fatal("catalog fixture needs one E-prefix skill, one saleable T-prefix skill, and attack")
	}
	c, client := besideNPC(t, w, db, "skill catalog buyer", n)
	id := int(c.ID)
	slot := givePet(t, w, id, petEnemy(t, g, 1), 3)
	const initialGold = 50000
	w.Do(func() {
		config := *n.npc
		config.Arg = "main_msg:选择技能|skill_rate:0.5|pet_skill:301,12,99999,0"
		n.npc = &config
		p := w.players[id]
		p.char.Gold = initialGold
		p.pets.Pets[slot].Skills[0] = enemySkill.ID
	})
	client.take()
	w.Talk(id, n.id)
	window, _ := find[*proto.NpcWindow](client.take())
	if window == nil {
		t.Fatal("skill shop did not open")
	}
	fields := strings.Split(window.Text, "|")
	if len(fields) != 9 || fields[3] != special.Name || fields[6] != attack.Name {
		t.Fatalf("shop should display just the two valid entries, in stock order: %q", window.Text)
	}

	w.NpcWindowReply(id, n.id, window.Seq, 0, "3|1|2|1")
	w.Do(func() {
		if w.players[id].char.Gold != initialGold {
			t.Error("an unlisted row was charged")
		}
	})
	w.Talk(id, n.id)
	client.take()
	w.NpcWindowReply(id, n.id, window.Seq, 0, "1|1|2|1")
	w.Do(func() {
		p := w.players[id]
		skills := p.pets.Pets[slot].Skills
		if skills[0] != enemySkill.ID || skills[1] != special.ID || p.char.Gold != initialGold-special.Price/2 {
			t.Errorf("displayed skill, owned skill or server quote mismatch: %v, gold=%d", skills, p.char.Gold)
		}
	})
}
