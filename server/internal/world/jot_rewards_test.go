package world

import (
	"slices"
	"strings"
	"testing"

	"sa/server/internal/data"
)

// Use only the completion event. The same counter has a separate consolation
// prize for withdrawing during the tour. Repeated entries are probability mass.
func TestJOTFinishItems(t *testing.T) {
	w, db, g := setup(t)
	c, _ := petOwner(t, w, db, "JOTprizes", 95, 40)
	for _, tc := range []struct{ end, items string }{
		{"ed1", "20128,18557,2109,2110,2111,69,59,269,2565,2566,69,59,269,2565,2566"},
		{"edb", "24141,20624,20593,20148,68,1063,58,68,2565,2566,68,1063,58,68,2565,2566,68,1063,58,68,2565,2566"},
	} {
		n := findNPC(t, w, "ExChangeMan", "jaruga/event/oev_"+tc.end)
		w.Do(func() {
			e := w.players[int(c.ID)]
			if tc.end == "edb" {
				e.setEventDone(2)
			}
			block, _, _ := strings.Cut(n.npc.Arg, "EventEnd")
			raw, _ := data.ArgField(block, "GetRandItem")
			pets, _ := data.ArgField(block, "GetPet")
			proof, _ := data.ArgField(block, "DelItem")
			if raw != tc.items || proof != "2564" || pets == "" || !slices.Contains(n.npc.Args, "file:jaruga/event/oev_"+tc.end) {
				t.Errorf("%s pool=%s proof=%s pets=%s", tc.end, raw, proof, pets)
				return
			}
			// Force one item at a time through the same native payment and delivery.
			for i, token := range strings.Split(raw, ",") {
				id := data.Atoi(token)
				def := g.Items[id]
				if def == nil || def.Image <= 0 {
					t.Errorf("item %d", id)
					continue
				}
				e.pets = parsePets("")
				e.inv = &inventory{}
				e.char.Charm = 40
				e.char.Level = 95
				e.char.Gold = 1000
				e.eqRand = 0
				w.placeOnFloor(e, n.floor, n.x, n.y+1, 3)
				w.addItem(e.inv, w.newItem(g.Items[2564]))
				forced := strings.Replace(block, "GetRandItem:"+raw, "GetRandItem:"+token, 1)
				if i == 0 {
					// A missing enemy must leave both the stone and the item draw unsettled.
					broken := strings.Replace(forced, "GetPet:"+pets, "GetPet:99999999", 1)
					inv, roster := e.inv.String(), e.pets.String()
					group := w.exEventCheck(e, broken, n)
					if group < 0 || w.exAcceptDel(e, n, exState{}, broken, group) || e.inv.String() != inv || e.pets.String() != roster || e.char.Gold != 1000 {
						t.Errorf("%s missing enemy took payment", tc.end)
					}
				}
				first, _, _ := strings.Cut(pets, ",")
				forced = strings.Replace(forced, "GetPet:"+pets, "GetPet:"+first, 1)
				group := w.exEventCheck(e, forced, n)
				if group < 0 || !w.exAcceptDel(e, n, exState{}, forced, group) || w.hasItem(e, 2564) || w.countItem(e, id) != 1 || e.pets.Pets[0] == nil {
					t.Errorf("%s failed payment for %d", tc.end, id)
					continue
				}
				slot := slices.IndexFunc(e.inv[:], func(it *Item) bool { return it != nil && it.ID == id })
				if slot < data.EquipSlots {
					t.Errorf("slot %d for %d", slot, id)
					continue
				}
				p := e.pets.Pets[0]
				target := 0
				if id == 2566 || id == 20624 {
					target = 1
				}
				p.VariableAI = 0
				if id == 20128 {
					w.itemUse(e, slot, target)
					if e.inv[slot] == nil || e.eqRand != 0 {
						t.Error("level 95 bypassed moon requirement")
					}
					e.char.Level = 120
				}
				w.itemUse(e, slot, target)
				switch id {
				case 18557:
					if e.inv[slot] == nil || e.eventDone(56) || w.exBagEntries(e, id) != 1 {
						t.Error("quest stone should remain without completing its quest")
					}
				case 24141:
					if e.char.Gold != 101000 || e.inv[slot] != nil || g.Items[20807].Argument != "20000" {
						t.Errorf("voucher balance %d", e.char.Gold)
					}
				case 2565:
					if e.char.Charm <= 40 || e.inv[slot] != nil {
						t.Error("charm herb")
					}
				case 2566:
					if p.VariableAI <= 0 || e.inv[slot] != nil {
						t.Error("loyalty food")
					}
				case 20148, 20593:
					expected := "0 7000 106 49"
					if id == 20593 {
						expected = "1 7000 106 49"
					}
					if e.floor != 7000 || e.x != 106 || e.y != 49 || e.inv[slot] != nil || strings.Join(strings.Fields(def.Argument), " ") != expected {
						t.Errorf("ticket %d reached %d %d,%d", id, e.floor, e.x, e.y)
					}
				case 20624:
					if def.UseFunc != "ITEM_changePetOwner" || e.inv[slot] == nil {
						t.Error("pen spent on unrestricted pet")
						continue
					}
					// A nickname created by a different account requires the same pen.
					key := e.char.AccountID + 1
					p.NameKey = &key
					p.FreeName = "旧名"
					owner := p.Owner
					w.itemUse(e, slot, 1)
					if !p.nameAllowed(e) || p.Owner != owner || p.FreeName != "旧名" || e.inv[slot] != nil {
						t.Error("reward pen failed to unlock")
					}
				default:
					if !slices.ContainsFunc(e.inv[:data.EquipSlots], func(it *Item) bool { return it != nil && it.ID == id }) {
						t.Errorf("could not equip %d (%s)", id, def.Name)
					}
					if id == 20128 && (e.eqRand < 100 || w.randEnemyPass(e)) {
						t.Error("moon necklace ineffective")
					}
				}
			}
		})
	}
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
