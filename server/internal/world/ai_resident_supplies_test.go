package world

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentUsesFieldRationBetweenTrainingFights(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 18, 10)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("missing native Abu B6 encounter area")
			return
		}
		e.char.Level, e.char.Vital = 43, 45
		maxHP, maxMP := w.maxHPMP(e)
		e.char.HP, e.char.MP = maxHP*2/3, maxMP
		e.inv = &inventory{}
		p.resident.training.assigned, p.resident.training.floor, p.resident.training.area = true, e.floor, area.Index
		for _, def := range game.Items {
			if residentMeat(def) && def.Field != 1 && argNum(def.Argument, "体", 0) >= 10 {
				e.inv[data.EquipSlots] = w.newItem(def)
				break
			}
		}
		before := decisionHP(e.char.HP, maxHP)
		if !w.prepareAIResident(e) || decisionHP(e.char.HP, maxHP) <= before || p.resident.returning {
			t.Errorf("resident should heal in the field before the next fight: HP=%d before=%d returning=%v",
				e.char.HP, before, p.resident.returning)
		}
	})
}

func TestResidentRaisesLaggingBattlePetThroughNativeAbuRoute(t *testing.T) {
	t.Run("FirstFloor", func(t *testing.T) {
		testResidentAbuPractice(t, 24, 25, 10001, 10006, 118, 663)
	})
	t.Run("SixthFloor", func(t *testing.T) {
		testResidentAbuPractice(t, 39, 40, 10006, 0, 118, 663)
	})
	t.Run("FromKoaoWithQuestPaper", func(t *testing.T) {
		testResidentAbuPractice(t, 39, 40, 10006, 0, 469, 627)
	})
}

func testResidentAbuPractice(t *testing.T, startLevel, target, floor, nextFloor, x, y int) {
	t.Helper()
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		w.rnd = rand.New(rand.NewPCG(15, 937))
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		e := w.placeAIActor(p, fishingOutskirts, x, y)
		e.char.Level, e.char.HP, e.char.Charm = 53, -1, 100
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
		if x == 469 {
			e.setEventNow(28)
			e.inv[data.EquipSlots] = w.newItem(w.game.Items[2507])
		}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = startLevel, 10000
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 8500, 8500, 8500, 6000
		pet.HP = w.petMaxHP(pet)
		pet.Exp = w.game.Battle.NextLevelExp(pet.Level) - 1
		now := w.now()
		w.now = func() time.Time { return now }
		r.training.known = map[int]residentTrainingSample{-31401: {
			UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1,
		}}
		if floor == 10006 {
			loadout := w.residentTrainingLoadout(e)
			r.training.known[478] = residentTrainingSample{UnsafeUntil: now, UnsafeLevel: e.char.Level, UnsafeLoadout: &loadout}
			ranks := w.rankResidentActions(e, w.residentDecisionState(e))
			investmentRanked := false
			for _, bid := range ranks {
				investmentRanked = investmentRanked || bid.Goal == "pet" && strings.Contains(bid.Reason, "投资战力")
			}
			if !investmentRanked {
				t.Fatal("the native Abu practice should compete as an investment after a failed loadout")
			}
		}
		if plan := w.residentAbuPetPractice(e); plan.floor != floor || plan.target != target {
			t.Fatalf("expected Abu practice on map %d up to Lv.%d, got %+v", floor, target, plan)
		}
		r.intent.Goal = "pet"
		e.noenemy = 1
		for range 2400 {
			now = now.Add(time.Second)
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			if e.fight != nil {
				room := e.fight.room
				w.aiBattleCommands(e)
				w.tryResolve(room)
			} else if pet.Level < target && !r.returning {
				if e.floor == floor {
					e.noenemy = 0
				}
				w.travelAIResident(e)
			} else {
				break
			}
		}
		if e.floor != floor || pet.Level < target || w.battleSeq == 0 || w.residentAbuPetPractice(e).floor != nextFloor {
			t.Fatalf("failed native Abu practice: map %d (%d,%d), pet level %d, battles %d, goal %q",
				e.floor, e.x, e.y, pet.Level, w.battleSeq, p.goal)
		}
		if x == 469 && (!w.hasItem(e, 2507) || !e.eventNow(28)) {
			t.Error("travel and practice should preserve the riddle paper and event")
		}
		for _, entry := range p.history {
			if entry.Kind == "战宠补练" {
				return
			}
		}
		t.Error("no history of the pet's XP and level-up")
	})
}

func TestResidentUsesNativeHealingForInjuredMount(t *testing.T) {
	w, _, game := setup(t)
	var def *data.ItemDef
	for _, candidate := range game.Items {
		m := game.Battle.Magics[candidate.MagicID]
		if m != nil && m.Func == "MAGIC_OtherRecovery" && m.Field == 0 &&
			candidate.MagicMP > 0 && data.EquipSlot(candidate.Type) >= 0 {
			def = candidate
			break
		}
	}
	if def == nil {
		t.Fatal("missing an equipped recovery spirit usable both in and out of battle")
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.inv[data.EquipSlot(def.Type)] = w.newItem(def)
		mount := w.petFromEnemy(game.Battle.Enemies[1481])
		mount.Level, mount.HP = 30, 1
		e.pets.Ride = e.pets.free()
		e.pets.Pets[e.pets.Ride] = mount
		hp, _ := w.maxHPMP(e)
		e.char.HP, e.char.MP = hp, 100
		if !w.residentFieldSpirit(e, hp, false) || mount.HP <= 1 || e.char.HP != hp || e.char.MP != 100-def.MagicMP {
			t.Errorf("field healing did not reach the injured mount: HP=%d MP=%d", mount.HP, e.char.MP)
			return
		}
		foe := enemyFighter(w, game.Battle.Enemies[1], 1, battle.EnemySlot(0))
		foe.Tactics = "gu:1"
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		if e.fight == nil {
			t.Error("could not start the test battle")
			return
		}
		f := e.fight.b.F[e.fight.slot]
		f.HP, f.MP = f.MaxHP, 100
		f.Ride = &battle.Mount{HP: 1, MaxHP: 100}
		cmd := w.residentBattleSpirit(e, f)
		if cmd == nil || cmd.Target != f.Slot || cmd.Kind != battle.Magic {
			t.Errorf("injured mount did not trigger native rider-targeted magic: %+v", cmd)
			return
		}
		e.fight.b.Surprised = -1
		e.fight.b.Resolve(map[int]battle.Command{f.Slot: *cmd})
		if f.Ride.HP <= 1 || f.HP != f.MaxHP || f.MP != 100-def.MagicMP {
			t.Errorf("native cast did not heal the mount: HP=%d MP=%d", f.Ride.HP, f.MP)
		}
	})
}

func TestResidentDeclinesExpensiveMarginalWeaponUpgrade(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingCircuit.gearShopFloor, 11, 10)
		e.char.Level, e.char.Gold, e.char.HP = 40, 50_000, -1
		for _, shop := range w.floors[e.floor] {
			if shop.npc == nil || !ordinaryAIShop(shop) {
				continue
			}
			for _, good := range w.npcShopGoods(shop) {
				if good.def.Name != "大的棍棒" || good.price != 5000 {
					continue
				}
				// Isolate the real shop item so the assertion covers the
				// price-to-upgrade rule independently of other stock.
				npc := *shop.npc
				npc.Arg = fmt.Sprintf("ItemList:%d|ChangeItemCost:%d", good.def.ID, good.price)
				probe := *shop
				probe.npc = &npc
				if goods := w.npcShopGoods(&probe); len(goods) != 1 || goods[0].price != good.price {
					t.Error("expected the original item price in the reduced test catalog")
					return
				}
				sellers := []*entity{&probe}
				item := w.newItem(good.def)
				for i, stats := range good.def.Mods {
					item.Mods[i] = stats[0]
				}
				item.Mods[data.ModAtk]--
				e.inv[data.SlotArm] = item
				if offer := w.residentEquipmentPurchase(e, sellers); offer.shop != nil {
					t.Error("spent 5000 on a one-attack upgrade")
				}
				item.Mods[data.ModAtk] -= 4
				if offer := w.residentEquipmentPurchase(e, sellers); offer.shop == nil {
					t.Error("the same price should be considered for a materially stronger weapon")
				}
				e.char.Gold = 20_000
				if offer := w.residentEquipmentPurchase(e, sellers); offer.shop != nil {
					t.Error("replacing a working weapon should preserve the resident's travel and supply capital")
				}
				e.inv[data.SlotArm] = nil
				if offer := w.residentEquipmentPurchase(e, sellers); offer.shop == nil {
					t.Error("the same budget should still consider a first real weapon")
				}
				return
			}
		}
		t.Error("missing native large club at the quoted Marinus price")
	})
}

func TestResidentBuysAffordableLv3RecoveryUpgradeOverLv1(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 5101, 12, 12)
		e.char.Level, e.char.Gold, e.char.HP = 90, 300_000, -1
		lv1, lv3 := game.Items[1012], game.Items[1058]
		if lv1 == nil || lv3 == nil || lv3.Cost != 16_665 {
			t.Fatalf("missing expected native Lv1/Lv3 recovery equipment: Lv1=%+v Lv3=%+v", lv1, lv3)
		}
		slot := residentGearSlot(e, lv1, w.residentItemValue)
		if slot < 0 || residentGearSlot(e, lv3, w.residentItemValue) != slot {
			t.Fatalf("recovery equipment must compare in the same slot: lv1 slot=%d", slot)
		}
		e.inv[slot] = w.newItem(lv1)
		if w.itemSpiritValue(lv3, nil) <= w.itemSpiritValue(lv1, e.inv[slot]) {
			t.Fatal("Lv3 healing value should exceed Lv1 instead of tying at a score cap")
		}
		// The cheaper self-only Lv3 armour must not displace the only pet heal.
		self := game.Items[1057]
		if self == nil || !w.residentKeepsRecoverySpirit(e, slot, self, nil) {
			t.Fatal("self-only replacement would strand the battle pet")
		}
		other := data.SlotHead
		e.inv[other] = w.newItem(lv3)
		if w.residentRecoveryUpgrade(e, slot, lv3) || w.residentKeepsRecoverySpirit(e, slot, self, nil) {
			t.Fatal("an equivalent field heal is already equipped")
		}
		e.inv[other] = nil
		var shops []*entity
		for _, shop := range w.floors[e.floor] {
			if shop.npc != nil && !shop.hidden() && ordinaryAIShop(shop) {
				shops = append(shops, shop)
			}
		}
		offer := w.residentEquipmentPurchase(e, shops)
		if offer.shop == nil || offer.good.def.ID != lv3.ID || offer.good.price != lv3.Cost {
			t.Fatalf("resident failed to choose the affordable Lv3 upgrade: %+v", offer)
		}
		gold := e.char.Gold
		if !w.upgradeResidentEquipment(e, shops) {
			t.Fatal("resident did not complete the native shop purchase")
		}
		if e.inv[slot] == nil || e.inv[slot].ID != lv3.ID || gold-e.char.Gold != offer.good.price ||
			e.char.Gold < w.residentCashReserve(e) {
			t.Fatalf("purchase must equip Lv3, debit its quote, and preserve reserve: item=%v spent=%d remain=%d reserve=%d",
				e.inv[slot], gold-e.char.Gold, e.char.Gold, w.residentCashReserve(e))
		}
		if next := w.residentEquipmentPurchase(e, shops); next.shop != nil &&
			data.EquipSlot(next.good.def.Type) == slot &&
			w.itemSpiritValue(next.good.def, nil) <= w.itemSpiritValue(lv3, e.inv[slot]) {
			t.Fatalf("resident should not rebuy or downgrade its stronger recovery spirit: %+v", next)
		}
		for range data.ItemSlots {
			if !w.equipResidentLoot(e) {
				break
			}
			if e.inv[slot].ID != lv3.ID {
				t.Fatal("swapped back while equipping loot")
			}
		}
		if e.inv[slot].ID != lv3.ID {
			t.Fatal("immediate swap back to obsolete armour")
		}
		magic, mp := w.equipMagic(e, slot)
		heal := argNum(" "+magic.Option, " ", 0)
		pet := w.petAt(e, e.pets.Battle)
		// A hatchling missing 16 HP does not meet the field threshold.
		for pet.Level < 80 {
			pet.Level++
			w.petLevelUp(pet)
		}
		petMaxHP := w.petMaxHP(pet)
		pet.HP = max(1, petMaxHP/3)
		oldPetHP, oldMP := pet.HP, e.char.MP
		charMaxHP, _ := w.maxHPMP(e)
		e.char.HP, e.char.MP = charMaxHP, max(oldMP, mp)
		oldMP = e.char.MP
		// Field healing varies from 90% to just under 110%, capped at max HP.
		minHP := min(oldPetHP+heal*9/10, petMaxHP)
		maxHP := min(oldPetHP+(heal*11-1)/10, petMaxHP)
		if !w.residentFieldSpirit(e, charMaxHP, false) || pet.HP < minHP || pet.HP > maxHP || e.char.MP != oldMP-mp {
			t.Fatalf("purchased Lv3 must use its native heal and MP values: magic=%+v heal=%d mp=%d pet=%d->%d MP=%d->%d",
				magic, heal, mp, oldPetHP, pet.HP, oldMP, e.char.MP)
		}
	})
}

func TestResidentBuysNativeHealingEquipmentAndUsesEnergyLoop(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold, p.char.Vital = 32, 4000, 50
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		offer := w.residentSupplyAt(e, fishingCircuit.gearShopFloor, false)
		if offer.shop == nil {
			t.Error("resident could not find the native Marinus spirit armor vendor")
			return
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
		if !w.startResidentSupplyScript(e) {
			t.Error("resident did not start the resupply script beside the spirit vendor")
			return
		}
		runResidentSupply(t, w, e)
		if !w.residentHasHealingSpirit(e) {
			t.Error("resident did not buy and equip a native healing spirit")
			return
		}
		if w.residentSupplyAt(e, fishingCircuit.clinicFloor, true).shop != nil {
			t.Error("resident budgeted for more potions with full MP")
		}
		e.char.MP = 0
		offer = w.residentSupplyAt(e, fishingCircuit.clinicFloor, true)
		if offer.shop == nil || offer.count < 1 || offer.count > 2 {
			t.Errorf("resident did not keep to the smaller clinic purchase: %+v", offer)
			return
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
		gold := e.char.Gold
		if !w.startResidentSupplyScript(e) {
			t.Error("resident did not start the resupply script for energy medicine")
			return
		}
		runResidentSupply(t, w, e)
		if gold-e.char.Gold != offer.good.price*offer.count {
			t.Error("resident did not buy energy medicine using native stone coins")
			return
		}
		if w.startResidentSupplyScript(e) {
			t.Error("resident skipped the cooldown and immediately bought more medicine")
		}
		verified := false
		for _, txn := range p.history {
			verified = verified || txn.Kind == "石币流水" && txn.GoldDelta == e.char.Gold-gold &&
				txn.GoldBalance != nil && *txn.GoldBalance == e.char.Gold
		}
		if !verified {
			t.Errorf("missing verified purchase in wallet history: %+v", p.history)
		}
		maxHP, _ := w.maxHPMP(e)
		e.char.HP, e.char.MP = maxHP/3, 80
		oldHP, oldMP := e.char.HP, e.char.MP
		if !w.residentFieldSpirit(e, maxHP, false) || e.char.HP <= oldHP || e.char.MP >= oldMP {
			t.Error("field spirit did not consume MP and restore health")
			return
		}
		enemy := game.Battle.Enemies[1]
		foe := battle.NewEnemy(battle.EnemySpec{Enemy: enemy, Temp: game.Battle.Temps[enemy.TempNo], Level: 1},
			battle.EnemySlot(0), game.Battle.Skills, w.rnd)
		foe.HP, foe.MaxHP = 10000, 10000
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		if ft == nil {
			t.Error("test battle did not start")
			return
		}
		player := ft.b.F[ft.slot]
		player.HP, player.MP = maxHP/3, 80
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Magic || !recoverySpirit(ft.cmd.Magic) || ft.cmd.Target != player.Slot {
			t.Errorf("resident battle decision did not use the equipped spirit: %+v", ft.cmd)
			return
		}
		player.MP = 0
		ft.cmd = nil
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.UseItem || !isEnergyRecovery(w.itemDef(e.inv[ft.cmd.ItemSlot])) {
			t.Errorf("resident did not use an energy dose after running out of MP: %+v", ft.cmd)
		}
	})
}

func TestResidentRestoresBenchPetsBeforeNextQuestGuard(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 30007, 16, 11)
		e.char.Level, e.char.HP, e.char.MP = 70, -1, 100
		starter := w.petAt(e, e.pets.Battle)
		if starter == nil {
			t.Fatal("fixture has no initial battle pet")
		}
		e.inv = &inventory{}
		def := game.Items[24138]
		e.inv[data.EquipSlot(def.Type)] = w.newItem(def)
		p.resident.script = &residentScriptRun{activityID: "shinku-cave", entryBattlePet: starter, casualtyCost: 1}
		starter.HP, e.pets.Battle = 1, -1
		for range 30 {
			if !w.prepareResidentGuardPets(e) {
				break
			}
		}
		if starter.HP*4 < 3*w.petMaxHP(starter) || w.petAt(e, e.pets.Battle) != starter {
			t.Fatalf("expected native field healing and reselection of the injured battle pet: HP=%d slot=%d", starter.HP, e.pets.Battle)
		}
	})
}

func TestResidentWithHealingSpiritBuysAndEquipsWeapon(t *testing.T) {
	w, _, game := setup(t)
	def, _ := magicItem(t, game, "MAGIC_OtherRecovery")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold, p.char.Str, p.char.Dex = 50, 4800, 80, 80
		e := w.placeAIActor(p, fishingCircuit.gearShopFloor, 10, 15)
		e.inv = &inventory{}
		// Give the resident its existing healing armour independently of the
		// weapon shop assortment, using the native inlay fields.
		armor := w.newItem(game.Items[1011])
		armor.Magic = &[2]int{def.MagicID, def.MagicMP}
		e.inv[data.SlotBody] = armor
		offer := w.residentSupplyAt(e, e.floor, false)
		if offer.shop == nil || data.EquipSlot(offer.good.def.Type) != data.SlotArm {
			t.Errorf("expected the resident to fill the empty weapon slot, got %+v", offer)
			return
		}
		goal := residentCounter(offer.shop)
		w.placeOnFloor(e, e.floor, goal.x, goal.y, 0)
		gold := e.char.Gold
		if !w.startResidentSupplyScript(e) {
			t.Fatal("resident did not start the resupply script for the empty weapon slot")
		}
		runResidentSupply(t, w, e)
		if e.inv[data.SlotArm] == nil ||
			e.inv[data.SlotArm].ID != offer.good.def.ID || e.char.Gold != gold-offer.good.price ||
			e.inv[data.SlotBody] != armor || w.startResidentSupplyScript(e) {
			t.Errorf("native purchase did not equip the weapon, preserve healing, and leave a spending cooldown")
		}
	})
}

func TestResidentProtectsAndCapturesLevelOneHumanDragon(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Charm, p.char.Dex = 45, 100, 80
		e := w.placeAIActor(p, 300, 511, 93)
		baby := game.Battle.Enemies[983]
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || !w.residentAreaOffersBaby(e, *area, baby.TempNo) ||
			w.residentAreaOffersBaby(e, *area, 1_000_000) || !w.residentCaptureAreaReady(e, *area) {
			t.Error("guide location did not match the native encounter or rejected a suitable hunter")
			return
		}
		spare := game.Battle.Enemies[1]
		prey := func(enemyID, slot int) *battle.Fighter {
			enemy := game.Battle.Enemies[enemyID]
			return battle.NewEnemy(battle.EnemySpec{Enemy: enemy, Temp: game.Battle.Temps[enemy.TempNo], Level: 1},
				battle.EnemySlot(slot), game.Battle.Skills, w.rnd)
		}
		dragon, other := prey(baby.ID, 0), prey(spare.ID, 1)
		dragon.HP, other.HP = 1, 2
		w.startBattleWith(e, []*battle.Fighter{dragon, other}, nil, nil)
		ft := e.fight
		if ft == nil {
			t.Error("test battle did not start")
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != other.Slot {
			t.Errorf("resident did not save the Lv.1 dragon and attack the other enemy: %+v", ft.cmd)
			return
		}
		other.HP, ft.cmd, ft.petCmd = 0, nil, nil
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != dragon.Slot ||
			ft.petCmd != nil && ft.petCmd.Kind == battle.Attack {
			t.Errorf("resident did not capture the dragon without a pet attack: %+v, %+v", ft.cmd, ft.petCmd)
			return
		}
		for range 4 {
			room := e.fight.room
			w.tryResolve(room)
			if hasPetOwnedBy(e.pets, dragon.Name, e.char.ID) {
				return
			}
			if e.fight == nil {
				break
			}
			w.aiBattleCommands(e)
		}
		t.Errorf("native capture did not add %s to the resident's pet bag", dragon.Name)
	})
}

func TestResidentUsesNativeRationOnBattlePetBeforeFirstEncounter(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 18, 10)
		e.char.HP, e.char.MP = -1, 100
		e.inv = &inventory{}
		var food *data.ItemDef
		for _, d := range game.Items {
			if residentMeat(d) && d.Field != 1 && argNum(d.Argument, "体", 0) >= 10 {
				food = d
				break
			}
		}
		if food == nil {
			t.Error("missing a field ration")
			return
		}
		e.inv[data.EquipSlots] = w.newItem(food)
		pet := w.petAt(e, e.pets.Battle)
		pet.HP = 1
		if !w.prepareAIResident(e) || pet.HP <= 1 || e.inv[data.EquipSlots] != nil || p.resident.returning {
			t.Errorf("expected native ration before the first encounter: pet HP %d, ration slot %v, retreat %v", pet.HP, e.inv[data.EquipSlots], p.resident.returning)
		}
	})
}

func TestResidentRaisesNativeBabyOutsideHomeVillage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		circuit *aiResidentCircuit
	}{{"Marinus", &fishingCircuit}, {"Samugir", &samugirCircuit}} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.RecordAIHistory = true
				w.rnd = rand.New(rand.NewPCG(15, 937))
				p := w.aiActors.profiles[aiCompanionProfiles]
				r := p.resident
				r.circuit = tc.circuit
				r.doorOffset = 0
				door := tc.circuit.leaveVillage[0]
				e := w.placeAIActor(p, tc.circuit.villageFloor, door.x, door.y)
				e.char.Level, e.char.HP, e.char.Charm = 35, -1, 100
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
				slot := e.pets.free()
				pet := w.petFromEnemy(game.Battle.Enemies[983])
				pet.Owner, pet.GetLevel = e.char.ID, 1
				e.pets.Pets[slot] = pet
				original := e.pets.Battle
				veteran := w.petAt(e, original)
				veteran.Level, veteran.VariableAI = 35, 10000
				veteran.Vital, veteran.Str, veteran.Tgh, veteran.Dex = 6500, 6500, 6500, 6000
				veteran.HP = w.petMaxHP(veteran)
				r.intent.Goal = "pet"
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 12
				if w.residentPetPracticeOffer(e) != slot {
					t.Errorf("resident cannot plan native practice from the village; active pet %d, target %d", original, slot)
					return
				}
				for range 2500 {
					now = now.Add(800 * time.Millisecond)
					p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
					e.stepTokens = 2
					if e.fight != nil {
						room := e.fight.room
						w.aiBattleCommands(e)
						w.tryResolve(room)
					} else if pet.Level < 6 {
						w.stepResidentPetPractice(e)
					} else {
						break
					}
				}
				if e.floor != fishingOutskirts || pet.Level < 6 || !measuredResidentGrowth(pet) {
					t.Errorf("native pet practice stalled: map %d at (%d,%d), pet level %d XP %d HP %d/%d, battles %d, offer %d", e.floor, e.x, e.y, pet.Level, pet.Exp, pet.HP, w.petMaxHP(pet), w.battleSeq, w.residentPetPracticeOffer(e))
					return
				}
				if _, ok := r.milestones[fmt.Sprintf("raised-pet:%d", pet.TempNo)]; !ok {
					t.Error("measured native growth was not recorded")
				}
				w.improveResidentBattlePet(e)
				if e.pets.Battle != original {
					t.Error("the resident should restore its previously prepared battle pet after practice")
				}
			})
		})
	}
}

func TestResidentKeepsIssuedYearBeastOnPracticePlanAgainstVeteran(t *testing.T) {
	testResidentIssuedYearBeastPractice(t, false)
}

func TestResidentUsesNativeExperienceBeanDuringYearBeastPractice(t *testing.T) {
	testResidentIssuedYearBeastPractice(t, true)
}

func testResidentIssuedYearBeastPractice(t *testing.T, withBean bool) {
	t.Helper()
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		w.rnd = rand.New(rand.NewPCG(35, 1904))
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		r.circuit = &fishingCircuit
		r.doorOffset = 0
		door := r.circuit.leaveVillage[0]
		e := w.placeAIActor(p, fishingVillage, door.x, door.y)
		e.char.Level, e.char.HP, e.char.Charm = 52, -1, 100
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
		veteran := w.petAt(e, e.pets.Battle)
		veteran.Level, veteran.Rank = 47, 5
		veteran.Vital, veteran.Str, veteran.Tgh, veteran.Dex = 4600, 5400, 4200, 5100
		veteran.HP = w.petMaxHP(veteran)
		yearBeast := w.petFromEnemy(game.Battle.Enemies[1797])
		yearBeast.Owner, yearBeast.Level, yearBeast.GetLevel = e.char.ID, 6, 0
		yearBeast.Vital, yearBeast.Str, yearBeast.Tgh, yearBeast.Dex = 1859, 3106, 1999, 2379
		yearBeast.Alloc, yearBeast.Rank, yearBeast.ModAI = [4]int{28, 45, 28, 35}, 0, 350
		yearBeast.VariableAI = 1602
		yearBeast.Born = &[4]int{1120, 1960, 1280, 1480}
		yearBeast.HP = w.petMaxHP(yearBeast)
		slot := 4
		e.pets.Pets[slot] = yearBeast
		r.returning = true

		if target := w.residentPetPracticeTarget(e, yearBeast); target != 16 {
			t.Errorf("issued year beast should be trained to the next safe milestone despite the veteran's current strength: target %d", target)
		}
		if selected := w.residentBabyForPractice(e); selected != slot {
			t.Errorf("issued year beast should be selected for supervised practice, got slot %d want %d", selected, slot)
		}
		yearBeast.Level = 16
		if target := w.residentPetPracticeTarget(e, yearBeast); target < 25 {
			t.Errorf("issued year beast should continue to the practical Lv.25 milestone, target=%d", target)
		}
		if selected := w.residentBabyForPractice(e); selected != slot {
			t.Errorf("underleveled issued year beast should remain selected after Lv.16, got slot %d want %d", selected, slot)
		}
		if anchor, area := w.residentPetPracticeAnchor(e, yearBeast.Level); area == nil {
			t.Errorf("Lv.16 year beast has no checked safe practice area at %+v", anchor)
		}
		yearBeast.Level = 6
		w.EnableFixedResidentLevelingCampaign()
		p.key = "ai-player:v1:1:shell"
		e.char.Gold = 297331
		var receipt *fakeClient
		var beanPower int
		if withBean {
			bean := game.Items[noviceExperienceBean]
			if bean == nil || bean.UseFunc != "ITEM_Addexp" {
				t.Fatal("missing native novice experience bean")
			}
			beanPower = argNum(bean.Argument, "增", 0)
			e.inv[data.EquipSlots] = w.newItem(bean)
			for _, power := range []int{beanPower, beanPower + 1} {
				active := addExp{power: power, secs: 60}
				e.addExp, e.char.AddExp = active, active.String()
				if w.useResidentYearBeastExperienceBean(e) || e.addExp != active || w.countItem(e, noviceExperienceBean) != 1 {
					t.Fatal("resident replaced an active equal or stronger boost")
				}
			}
			e.addExp, e.char.AddExp = addExp{}, ""
			receipt = &fakeClient{}
			e.client = receipt
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 12
		for range 14_000 {
			now = now.Add(800 * time.Millisecond)
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			if e.fight != nil {
				room := e.fight.room
				w.aiBattleCommands(e)
				w.tryResolve(room)
			} else if yearBeast.Level > 16 && !r.returning && w.residentAbuPetPractice(e).target > yearBeast.Level {
				break
			} else {
				w.stepAIResident(e)
			}
		}
		if yearBeast.Level <= 16 || w.battleSeq == 0 || e.pets.Battle != slot {
			t.Errorf("year beast practice did not produce actual levels: floor %d (%d,%d), pet Lv.%d XP %d HP %d/%d, battles %d, battle slot %d, goal %q",
				e.floor, e.x, e.y, yearBeast.Level, yearBeast.Exp, yearBeast.HP, w.petMaxHP(yearBeast), w.battleSeq, e.pets.Battle, p.goal)
			return
		}
		if r.training.outcome.PetDowns > 0 {
			t.Errorf("the safe practice route knocked the year beast down %d times", r.training.outcome.PetDowns)
		}
		if next := w.residentAbuPetPractice(e); next.target <= yearBeast.Level {
			t.Errorf("the trained year beast should qualify for another safe practice stage, got level %d target %d", yearBeast.Level, next.target)
		}
		if withBean && (e.addExp.power != beanPower || e.addExp.secs <= 0 || e.char.AddExp != e.addExp.String() ||
			w.countItem(e, noviceExperienceBean) != 0 || !strings.Contains(fmtMsgs(receipt.take()), "学习经验的能力提升了")) {
			t.Errorf("missing native item use receipt or persisted character effect: %+v, saved effect %q, beans %d",
				e.addExp, e.char.AddExp, w.countItem(e, noviceExperienceBean))
		}
		t.Logf("issued wind year beast reached Lv.%d through %d native encounters with %d pet knockdowns; next Abu target=%d",
			yearBeast.Level, w.battleSeq, r.training.outcome.PetDowns, w.residentAbuPetPractice(e).target)
	})
}

func TestResidentBridgesMeasuredPetPracticeIntoNativeAbu(t *testing.T) {
	for _, circuit := range []*aiResidentCircuit{&fishingCircuit, &samugirCircuit} {
		t.Run(fmt.Sprint(circuit.villageFloor), func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.rnd = rand.New(rand.NewPCG(15, 937))
				p := w.aiActors.profiles[aiCompanionProfiles]
				r := p.resident
				r.circuit, r.doorOffset = circuit, 0
				door := circuit.leaveVillage[0]
				e := w.placeAIActor(p, circuit.villageFloor, door.x, door.y)
				e.char.Level, e.char.HP, e.char.Charm = 53, -1, 100
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
				e.char.Elder = -1
				if circuit.villageFloor == samugirCircuit.villageFloor {
					e.char.Hometown = 0
				}
				e.pets.Ride = -1
				pet := w.petFromEnemy(game.Battle.Enemies[w.aiActorMountEnemy(e)])
				if pet == nil {
					t.Error("no native compatible mount candidate")
					return
				}
				pet.Owner, pet.GetLevel, pet.VariableAI = e.char.ID, 1, 10000
				for pet.Level < 6 {
					w.petGainExp(e, pet, game.Battle.NextLevelExp(pet.Level))
				}
				pet.HP = w.petMaxHP(pet)
				slot := e.pets.free()
				e.pets.Pets[slot] = pet
				r.intent.Goal = "pet"
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 12
				if w.residentPetPracticeOffer(e) != slot {
					goal, area := w.residentPetPracticeAnchor(e, pet.Level)
					t.Errorf("measured compatible pet was not offered the next practice stage: selected=%d want=%d target=%d growth=%t raised=%t loyalty=%d HP=%d/%d goal=%+v area=%v",
						w.residentPetPracticeOffer(e), slot, w.residentPetPracticeTarget(e, pet), measuredResidentGrowth(pet),
						w.residentRaisedFromLevelOne(pet), w.petLoyalty(e, pet), pet.HP, w.petMaxHP(pet), goal, area)
					return
				}
				visitedClinic := false
				injureBeforeTraining := circuit.villageFloor == samugirCircuit.villageFloor
				if injureBeforeTraining {
					e.noenemy = 1
				}
				for range 14_000 {
					now = now.Add(800 * time.Millisecond)
					p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
					e.stepTokens = 2
					visitedClinic = visitedClinic || e.floor == circuit.clinicFloor
					if injureBeforeTraining && r.practicePet == pet {
						// Exercise clinic recovery regardless of the first enemy roll.
						pet.HP = 1
						injureBeforeTraining = false
						e.noenemy = 0
					}
					if e.fight != nil {
						room := e.fight.room
						w.aiBattleCommands(e)
						w.tryResolve(room)
					} else if pet.Level >= 16 && !r.returning && w.residentAbuPetPractice(e).target > 0 {
						break
					} else {
						w.improveResidentBattlePet(e)
						if r.returning {
							w.stepAIResident(e)
						} else if !w.prepareAIResident(e) && !r.returning && !w.stepResidentPetPractice(e) {
							break
						}
					}
				}
				if pet.Level < 16 || w.battleSeq == 0 {
					t.Errorf("next practice stage stalled: floor %d (%d,%d), pet Lv.%d XP %d HP %d/%d, battles %d, goal %q",
						e.floor, e.x, e.y, pet.Level, pet.Exp, pet.HP, w.petMaxHP(pet), w.battleSeq, p.goal)
					return
				}
				t.Logf("raised to Lv.%d in %d native encounters", pet.Level, w.battleSeq)
				if w.battleSeq > 600 {
					t.Error("the project should move on from village-gate experience")
				}
				if circuit.villageFloor == samugirCircuit.villageFloor && !visitedClinic {
					t.Error("the injured Samugir pet should resume the same project after clinic care")
				}
				w.improveResidentBattlePet(e)
				if e.pets.Battle != slot || w.residentAbuPetPractice(e).floor != 10001 {
					t.Error("the now Lv.16 pet should stay in the project and qualify for the native Abu route")
				}
			})
		})
	}
}

func TestFixedCampaignReturnsFromForeignRouteToPracticeYearBeast(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		e := w.placeAIActor(p, 300, 528, 149)
		e.char.Level, e.char.HP, e.char.Charm = 60, -1, 100
		horse := w.petFromEnemy(game.Battle.Enemies[1797])
		horse.Owner, horse.Level, horse.VariableAI = e.char.ID, 3, 10000
		horse.HP = w.petMaxHP(horse)
		e.pets.Pets[3] = horse
		p.resident.nativeRouteID = "giiru-danna-training"
		w.stepAIResident(e)
		if !p.resident.returning || e.pets.Pets[3] != horse {
			t.Errorf("the fixed campaign should leave the unrelated Danna route and preserve its underleveled year beast: returning=%t floor=%d", p.resident.returning, e.floor)
		}
	})
}

func TestResidentTrainingMeatKeepsProtectedFood(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 114, 662)
		e.char.Gold = 33000
		e.inv[data.EquipSlots] = w.newItem(game.Items[1235])
		protected := w.newItem(game.Items[1235])
		protected.QuestReward = true
		e.inv[data.EquipSlots+1] = protected
		for i := 0; i < data.EquipSlots; i++ {
			e.inv[i] = nil
		}
		w.dropResidentTrainingMeat(e)
		if e.inv[data.EquipSlots] == nil {
			t.Error("field ration discarded without a healing spirit")
		}
		gear := game.Items[24138]
		e.inv[data.EquipSlot(gear.Type)] = w.newItem(gear)
		w.EnableFixedResidentLevelingCampaign()
		e.aiActor.key = "ai-player:v1:1:reef"
		e.char.Level = 32
		for i := data.EquipSlots + 2; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(game.Items[1247])
		}
		enemy := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 1, HP: 1, MaxHP: 1}
		w.startBattleWith(e, []*battle.Fighter{enemy}, nil, nil)
		w.endBattle(e.fight.room, 0)
		if e.inv[data.EquipSlots] != nil || e.inv[data.EquipSlots+1] != protected {
			t.Error("ordinary meat should be dropped and quest reward kept")
		}
	})
}
