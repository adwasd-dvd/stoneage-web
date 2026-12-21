package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentOptionalIntake(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		w.Rules.SharedGroundPets = true
		e.inv = &inventory{}
		_, valuable := residentTestJunk(t, w, e)
		fill := func(free int) {
			e.inv = &inventory{}
			for i := data.EquipSlots; i < data.ItemSlots-free; i++ {
				e.inv[i] = w.newItem(g.Items[2414])
				e.inv[i].QuestReward = true
			}
		}
		item := func(d *data.ItemDef) *entity {
			return &entity{kind: "item", ground: &ground{item: w.newItem(d), owner: 999}}
		}
		check := func(label string, obj *entity, want bool) {
			t.Helper()
			inv, pets, gold := *e.inv, e.pets.Pets, e.char.Gold
			if got := w.residentLootOffer(e, obj, w.residentIntakeRoom(e)).score > 0; got != want {
				t.Errorf("%s admitted=%v want=%v", label, got, want)
			}
			if inv != *e.inv || pets != e.pets.Pets || gold != e.char.Gold {
				t.Errorf("%s changed holdings", label)
			}
		}
		goods, meat, box := item(valuable), item(g.Items[1612]), item(g.Items[25833])
		fill(1)
		check("one slot, resale only", goods, false)
		check("ration shortage", meat, true)
		fill(9)
		check("confirmed shop", goods, true)
		fill(8)
		check("protect working room", goods, false)
		weapon := item(g.Items[100])
		check("usable upgrade", weapon, true)
		held := *weapon.ground.item
		e.inv[data.ItemSlots-1] = &held
		check("pending upgrade in bag", weapon, false)
		fill(8)
		var medicine *data.ItemDef
		for id, d := range g.Items {
			if isBattleRecovery(d) && !residentMeat(d) && !d.DropAtLogout && !d.VanishDrop &&
				d.Type != data.ItemWares && d.Name != "" && d.Name[0] != '*' && (medicine == nil || id < medicine.ID) {
				medicine = d
			}
		}
		if medicine == nil {
			t.Fatal("missing ordinary recovery item")
		}
		check("missing medicine", item(medicine), true)
		for i := range residentRecoveryStockLimit {
			e.inv[data.ItemSlots-1-i] = w.newItem(medicine)
		}
		check("stocked medicine", item(medicine), false)
		fill(2)
		r.intent = residentIntent{Goal: "forage", Until: now.Add(time.Minute)}
		check("two forage slots", meat, false)
		*now = now.Add(time.Minute)
		check("expired forage", meat, true)
		r.intent = residentIntent{}
		fill(4)
		for i := range 4 {
			e.inv[data.EquipSlots+i] = w.newItem(g.Items[1612])
		}
		check("enough rations", meat, false)
		e.inv[data.EquipSlots].QuestReward = true
		check("reward does not feed", meat, true)
		fill(2)
		program := &activities.Script{ID: "capacity", Contract: &activities.ScriptContract{Requires: activities.ContractRequires{
			FreeBag: 1, FreePetSlots: 2, Items: []activities.ContractItem{{ID: valuable.ID, Count: 1}},
		}}}
		r.script = &residentScriptRun{residentScriptFrame: residentScriptFrame{script: program}, expires: now.Add(time.Hour)}
		check("needed input", goods, true)
		e.inv[data.ItemSlots-1] = w.newItem(valuable)
		check("contract room", meat, false)
		fill(12)
		for i := 0; i < PetSlots-2; i++ {
			e.pets.Pets[i] = &Pet{Owner: e.char.ID, TempNo: 1, Level: 20, GetLevel: 2, HP: 30, Vital: 1000, Str: 1000, Tgh: 1000, Dex: 1000, VariableAI: 10000}
		}
		e.pets.Battle, e.pets.Ride = 0, -1
		check("box needs two inventories", box, false)
		r.script = nil
		check("spare capacity for box", box, true)
		e.pets.Following = &Pet{Level: 1}
		check("leave room for follower", box, false)
		e.pets.Following = nil
		r.intent = residentIntent{Goal: "quest", Until: now.Add(time.Minute), Ranking: &[13]residentBid{{Goal: "quest", Quest: "capacity"}}}
		w.aiActors.activityScripts = map[string]*activities.Script{"capacity": program}
		e.inv[data.ItemSlots-1] = box.ground.item
		if w.stepResidentUsefulItems(e) || e.inv[data.ItemSlots-1] != box.ground.item {
			t.Error("opened held box using a newly committed slot")
		}
		*now = now.Add(5 * time.Second)
		program.Contract.Requires = activities.ContractRequires{Items: []activities.ContractItem{{ID: box.ground.item.ID, Count: 1}}}
		if w.stepResidentUsefulItems(e) || e.inv[data.ItemSlots-1] != box.ground.item {
			t.Error("opened a required box before the quest started")
		}
		program.Contract.Requires.FreePetSlots = 2
		e.inv[data.ItemSlots-1] = nil
		r.intent = residentIntent{}
		pet := *e.pets.Pets[0]
		pet.Owner = 999
		obj := &entity{kind: "pet", ground: &ground{pet: &pet, owner: 999, putTime: now.Add(-6 * time.Second)}}
		check("duplicate without improvement", obj, false)
		pet.Vital, pet.Str, pet.Dex = 20000, 20000, 20000
		check("stronger recruit", obj, true)
		r.script = &residentScriptRun{residentScriptFrame: residentScriptFrame{script: program}, expires: now.Add(time.Hour)}
		check("keep committed pet slots", obj, false)
		r.script = nil
		for i := 1; i < PetSlots; i++ {
			e.pets.Pets[i] = nil
		}
		e.pets.Pets[0].TempNo = 983
		if w.residentWantsOrdinaryBaby(e, 983) {
			t.Error("second ordinary prospect of the same species")
		}
		if !w.residentOrdinaryProspect(e, 983, true) {
			t.Error("directed hunt lost its second candidate")
		}
		if !w.residentWantsOrdinaryBaby(e, 984) {
			t.Error("no room for a new prospect")
		}
		e.pets.Pets[1] = &Pet{TempNo: 985, Level: 1, GetLevel: 1, Born: &[4]int{}}
		if w.residentWantsOrdinaryBaby(e, 984) {
			t.Error("second unmeasured prospect")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// Exercise the actual pickup and the next poll, not just the offer.
func TestResidentOptionalIntakeOnGround(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.inv = &inventory{}
		_, valuable := residentTestJunk(t, w, e)
		const first = data.EquipSlots
		for i := first; i < data.ItemSlots-3; i++ {
			e.inv[i] = w.newItem(g.Items[2414])
			e.inv[i].QuestReward = true
		}
		before, pets, gold := *e.inv, e.pets.Pets, e.char.Gold
		r.intent = residentIntent{Goal: "forage", Until: now.Add(time.Minute)}
		drop := func(d *data.ItemDef) *entity {
			return w.putGround(e.floor, e.x, e.y, "item", d.Name, d.Image, &ground{owner: 999, item: w.newItem(d)})
		}
		spare := drop(valuable)
		food := drop(g.Items[1612])
		if !w.collectResidentLoot(e) || w.floors[e.floor][food.id] != nil || w.freeBagSlots(e) != residentForageSlots {
			t.Error("failed to restock with one discretionary slot")
		}
		more := drop(g.Items[1612])
		for range 3 {
			*now = now.Add(4 * time.Second)
			if w.collectResidentLoot(e) {
				t.Error("consumed a committed slot")
			}
		}
		if w.floors[e.floor][spare.id] != spare || w.floors[e.floor][more.id] != more || w.freeBagSlots(e) != residentForageSlots || r.intent.Goal != "forage" {
			t.Error("lost forage capacity or goal")
		}
		for i, it := range before {
			if it != nil && e.inv[i] != it {
				t.Error("lost protected item")
			}
		}
		if pets != e.pets.Pets || gold != e.char.Gold {
			t.Error("changed pet or cash")
		}
		r.intent = residentIntent{}
		*now = now.Add(4 * time.Second)
		if !w.collectResidentLoot(e) || w.floors[e.floor][more.id] != nil {
			t.Error("cancelled reservation blocked food")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
