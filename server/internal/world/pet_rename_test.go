package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPetPenTrade(t *testing.T) {
	w, db, g := setup(t)
	seller, _ := petOwner(t, w, db, "penSeller", 40, 60)
	buyer, bc := petOwner(t, w, db, "penBuyer", 40, 60)
	a, b := int(seller.ID), int(buyer.ID)
	w.Do(func() {
		s, d := w.players[a], w.players[b]
		w.placeOnFloor(d, s.floor, s.x+1, s.y, 1)
		s.dir = 5
	})
	k := givePet(t, w, a, petEnemy(t, g, 1), 10)
	w.PetRename(a, k, "老名字")
	w.SetFlags(b, fsTrade)
	w.Trade(a, "request", 0, 0)
	w.Trade(a, "pet", k, 0)
	w.Trade(a, "lock", 0, 0)
	w.Trade(b, "lock", 0, 0)
	w.Trade(a, "ok", 0, 0)
	w.Trade(b, "ok", 0, 0)
	const slot = data.EquipSlots
	w.PetRename(b, 0, "跳过锁")
	w.Do(func() {
		d := w.players[b]
		p := d.pets.Pets[0]
		if p == nil || p.Owner != buyer.ID || p.FreeName != "老名字" || w.petInfo(d, 0).CanRename {
			t.Errorf("trade lock %+v", p)
			return
		}
		d.inv[slot] = w.newItem(g.Items[20624])
		d.inv[slot].Pile = 2
		w.itemsChanged(d)
	})
	if t.Failed() {
		return
	}
	bc.take()
	w.ItemUse(b, slot, 0)
	w.ItemUse(b, slot, 1)
	msgs := bc.take()
	pets, ok := find[*proto.Pets](msgs)
	if !ok || len(pets.Pets) != 1 || !pets.Pets[0].CanRename || pets.Pets[0].FreeName != "老名字" {
		t.Fatal(fmtMsgs(msgs))
	}
	if raw, _ := json.Marshal(pets); strings.Contains(string(raw), "nameKey") {
		t.Fatal("private name key in pet status")
	}
	w.ItemUse(b, slot, 1)
	reload := func() {
		t.Helper()
		<-w.Leave(b, bc)
		saved, err := db.GetCharacter(t.Context(), buyer.AccountID, buyer.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, bc)
		bc.take()
	}
	reload()
	w.Do(func() {
		d := w.players[b]
		p := d.pets.Pets[0]
		if p == nil || p.Owner != buyer.ID || p.FreeName != "老名字" || !p.nameAllowed(w.players[a]) || !w.petInfo(d, 0).CanRename || w.countItem(d, 20624) != 1 {
			t.Error("unlock did not persist or consumed twice")
		}
	})
	w.PetRename(b, 0, "新名字")
	reload()
	w.Do(func() {
		d := w.players[b]
		p := d.pets.Pets[0]
		if p == nil || !p.nameAllowed(d) || p.nameAllowed(w.players[a]) || p.FreeName != "新名字" || p.Owner != buyer.ID {
			t.Error("nickname lock not rebound")
			return
		}
		sibling := *d
		sibling.char.ID += 1000
		if !p.nameAllowed(&sibling) {
			t.Error("same account blocked")
		}
		w.renamePet(d, 0, p.Name)
		if !p.nameAllowed(w.players[a]) {
			t.Error("original name left locked")
		}
		w.renamePet(d, 0, "再命名")
		w.renamePet(d, 0, "")
		if !p.nameAllowed(w.players[a]) {
			t.Error("empty name left locked")
		}
	})
	if !w.Flush(5*time.Second) || w.Panics() != 0 {
		t.Fatal("save failed")
	}
}

func TestPetPenResident(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 47, 82)
		other := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 1000, 47, 82)
		e.pets = parsePets("")
		p := w.petFromEnemy(g.Battle.Enemies[10])
		p.TempNo = transPetRebel
		p.Level = 79
		p.Owner = other.char.ID
		e.pets.Pets[0] = p
		const slot = data.EquipSlots
		e.inv[slot] = w.newItem(g.Items[20624])
		if p.nameAllowed(e) || !p.nameAllowed(other) {
			t.Error("legacy lock")
		}
		for _, protect := range []func(*Pet){func(p *Pet) { p.Guard = true }, func(p *Pet) { p.Away = true }, func(p *Pet) { p.CommissionID = 42 }, func(p *Pet) { p.Egg = &PetEgg{Feeds: 1} }} {
			copy := *p
			protect(&copy)
			e.pets.Pets[0] = &copy
			w.itemUse(e, slot, 1)
			if e.inv[slot] == nil || copy.NameKey != nil {
				t.Error("protected pet changed")
				return
			}
		}
		e.pets.Pets[0] = p
		w.itemUse(e, slot, 1)
		if e.inv[slot] != nil || p.Owner != other.char.ID || !p.nameAllowed(e) {
			t.Error("unlock changed owner or failed")
			return
		}
		w.renamePet(e, 0, "起名字")
		saved := parsePets(e.pets.String()).Pets[0]
		if saved.Owner != other.char.ID || saved.nameAllowed(other) || !saved.nameAllowed(e) || saved.FreeName != "起名字" {
			t.Error("resident name permission")
		}
	})
}

func TestPetPenGuide(t *testing.T) {
	var b AIActorBrain
	for _, q := range []string{"#20624", "宠物魔术笔怎么用？", "交易来的宠物怎么改名"} {
		hits := b.QueryGuide(q)
		if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, "#20624") || len([]rune(hits[0].Excerpt)) > MaxChatRunes {
			t.Fatal(hits)
		}
	}
}
