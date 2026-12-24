package world

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentAngelMissionEarthKitchenAndWarriorDialogue(t *testing.T) {
	w, db := residentEarthTestWorld(t)
	w.Do(func() {
		clock := w.now
		now := w.started
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		p, q := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		p.char.Level, p.char.EndEvents = 30, "4"
		q.char.Level, q.char.EndEvents = 100, "4,81,102"
		a := w.placeAIActor(p, earthWarriors, 31, 29)
		h := w.placeAIActor(q, earthWarriors, 31, 28)
		m, err := w.offerAngelMission(a, h, earthAngelMission)
		if err != nil || !w.stepResidentAngelHandoff(a) {
			t.Errorf("residents could not start the original mission: %+v, %v", m, err)
			return
		}
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelHandoff(a) || !w.passCheck(h, "HERO_I_NOW=1") {
			t.Error("hero did not receive the bound token")
			return
		}
		visitedKitchen := false
		for range 220 {
			now = now.Add(2 * time.Second)
			w.stepResidentAngelJourney(h)
			visitedKitchen = visitedKitchen || h.floor == earthKitchen
			if h.eventDone(earthReport) && h.eventNow(earthMeal) {
				break
			}
		}
		if !visitedKitchen || !h.eventDone(earthReport) || !h.eventNow(earthMeal) {
			t.Errorf("resident did not walk the original entry and follow Kuga and Carf: floor=%d pos=%d,%d goal=%s now=%s done=%s",
				h.floor, h.x, h.y, q.goal, h.char.NowEvents, h.char.EndEvents)
			return
		}
		if !w.Flush(time.Second) {
			t.Error("resident quest state failed to flush")
			return
		}
		if m, err := db.FindAngelMission(t.Context(), h.angelMissionActor()); err != nil || m.State != store.AngelMissionActive {
			t.Errorf("preparatory dialogue must keep the assignment active: %+v, %v", m, err)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("isolated earth quest replay logged a panic")
	}
}

func residentEarthTestWorld(t *testing.T) (*World, store.Store) {
	t.Helper()
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack and original game data")
	}
	_, db, base := setup(t)
	game := *base
	game.NPCs = maps.Clone(base.NPCs)
	game.NPCs[angelRewardFloor] = append([]data.NPC(nil), game.NPCs[angelRewardFloor]...)
	if err := game.ApplyAngelMissionData(pack); err != nil {
		t.Fatal(err)
	}
	w := New(&game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	go w.Run(ctx)
	t.Cleanup(cancel)
	return w, db
}

func TestResidentAngelMissionBuysAndCooksNativeDish(t *testing.T) {
	w, _ := residentEarthTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Gold = 100000
		e := w.placeAIActor(profile, 1003, 17, 13)
		slot := e.pets.Battle
		if slot < 0 {
			t.Error("resident fixture has no starter pet")
			return
		}
		pet := e.pets.Pets[slot]
		if pet.Slot < 2 {
			t.Error("resident fixture must have room to learn cooking")
			return
		}
		startGold := e.char.Gold
		if !w.teachResidentEarthCooking(e) || e.char.Gold >= startGold || !slices.Contains(pet.Skills[:], earthCookingSkill) {
			t.Errorf("resident did not buy the native cooking skill: skills=%v balance=%d", pet.Skills, e.char.Gold)
			return
		}

		shopFor := func(item int) *entity {
			for _, floor := range []int{2009, 5542} {
				for _, n := range w.floors[floor] {
					if n.npc == nil || !ordinaryAIShop(n) || n.hidden() {
						continue
					}
					for _, good := range w.npcShopGoods(n) {
						if good.def.ID == item {
							return n
						}
					}
				}
			}
			return nil
		}
		for _, recipe := range earthRecipes {
			for _, id := range recipe.ingredients {
				if shopFor(id) == nil {
					t.Errorf("native markets do not sell recipe ingredient %d", id)
					return
				}
			}
		}

		for i := range earthRecipes {
			recipe := &earthRecipes[i]
			if w.countItem(e, recipe.result) > 0 {
				continue
			}
			if chosen := w.residentEarthRecipe(e); chosen != recipe {
				t.Errorf("did not select the next missing dish %d", recipe.result)
				return
			}
			for range 128 {
				for _, id := range recipe.ingredients {
					if w.countItem(e, id) != 0 {
						continue
					}
					shop := shopFor(id)
					// Start this substep at the market counter to isolate the
					// shopper and recipe from inter-island transport.
					w.placeOnFloor(e, shop.floor, shop.x+1, shop.y, e.dir)
					before := e.char.Gold
					if !w.prepareResidentEarthDish(e, recipe) || w.countItem(e, id) != 1 || e.char.Gold >= before {
						t.Errorf("resident did not pay for recipe ingredient %d at native market %d", id, shop.floor)
						return
					}
				}
				e.lastMerge = 0
				if !w.prepareResidentEarthDish(e, recipe) {
					t.Error("prepared pet did not attempt the original recipe")
					return
				}
				if w.countItem(e, recipe.result) == 1 {
					break
				}
				for slot, item := range e.inv[data.EquipSlots:] {
					if item != nil && item.Merged && !isEarthQuestDish(item.ID) {
						e.inv[data.EquipSlots+slot] = nil
					}
				}
			}
			if w.countItem(e, recipe.result) != 1 {
				t.Errorf("native kitchen did not produce recipe %d in 128 attempts", recipe.result)
				return
			}
		}
		if recipe := w.residentEarthRecipe(e); recipe != nil {
			t.Errorf("offered more cooking after preparing all five dishes: %+v", recipe)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("isolated resident cooking replay logged a panic")
	}
}

func TestResidentAngelMissionEarthNativeGateBossAndRewards(t *testing.T) {
	w, db := residentAngelRegionalWorld(t, true)
	gate := findNPC(t, w, "WarpMan", "file:add80/sa75/angel/earth_10_6.arg")
	carf := findNPC(t, w, "ExChangeMan", "file:add80/eden2/fight/fight-carf")
	reward := findNPC(t, w, "ExChangeMan", "file:sa75/angel/angelitem")
	king := transNPC(t, w)
	elderTemplate := petEnemy(t, w.game, 2)
	w.Do(func() {
		now, clock := w.started, w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(31, 17))
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p, q := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		p.char.Level, p.char.EndEvents = 30, "4"
		q.char.Level, q.char.EndEvents = 100, "4,81,102"
		a := w.placeAIActor(p, gate.floor, gate.x+1, gate.y)
		h := w.placeAIActor(q, gate.floor, gate.x+1, gate.y+1)
		m, err := w.offerAngelMission(a, h, earthAngelMission)
		if err != nil || !w.stepResidentAngelHandoff(a) {
			t.Errorf("could not accept original assignment: %+v, %v", m, err)
			return
		}
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelHandoff(a) {
			t.Error("could not hand off the native token")
			return
		}
		// Start at the original island stage with the earlier dialogues
		// and shell accounted for by the fixture. The fangs are earned below.
		h.setEventDone(earthReport)
		h.setEventDone(earthMeal)
		h.setEventNow(earthHunt)
		w.addItem(h.inv, w.newItem(w.game.Items[earthAccessShell]))
		w.itemsChanged(h)
		w.Rules.EncounterRate = 3
		// The original fixture also raises survivability to account for
		// surprise attacks before simulated victory.
		h.char.Vital, h.char.Tgh, h.char.HP, h.char.Gold = 10000, 10000, -1, 250000
		encounters := 0
		for range 12000 {
			if w.countItem(h, earthFang) >= 5 {
				break
			}
			now = now.Add(2 * time.Second)
			if h.aiActor.resident.returning {
				// Exercise the native healer without adding unrelated field
				// fights to this deterministic gate-and-reward replay.
				w.Rules.EncounterRate = 0
				w.stepResidentAngelClinic(h)
				w.Rules.EncounterRate = 3
				continue
			}
			w.stepResidentAngelJourney(h)
			if h.fight == nil {
				continue
			}
			room := h.fight.room
			if room.npc != nil {
				t.Error("fang farming called an NPC fight instead of the original encounter table")
				return
			}
			encounters++
			for _, f := range room.b.F {
				if f != nil && !f.Player {
					f.HP, f.KilledBy = 0, h.fight.slot
				}
			}
			w.resolveTurn(room)
			for slot, item := range h.inv[data.EquipSlots:] {
				if item != nil && item.ID != earthFang && item.ID != earthAccessShell && item.ID != heroTokenID {
					h.inv[data.EquipSlots+slot] = nil
				}
			}
		}
		teeth := w.countItem(h, earthFang)
		if teeth < 5 || encounters == 0 {
			t.Errorf("walking did not collect five native fangs: encounters=%d teeth=%d floor=%d x=%d y=%d hp=%d gold=%d returning=%t goal=%q",
				encounters, teeth, h.floor, h.x, h.y, h.char.HP, h.char.Gold, h.aiActor.resident.returning, h.aiActor.goal)
			return
		}
		w.Rules.EncounterRate = 0
		// Begin the boss check with a prepared native battle pet, independent
		// of the damage and loyalty losses in the accelerated fang fixture.
		h.char.HP = -1
		bossPet := w.petFromEnemy(w.game.Battle.Enemies[55])
		bossPet.Owner = h.char.ID
		bossPet.addVariableAI((100 - w.petLoyalty(h, bossPet)) * 100)
		h.pets.Battle = w.addPet(h, bossPet)
		if h.pets.Battle < 0 {
			t.Error("fixture could not prepare a pet for the boss")
			return
		}
		for range 100 {
			now = now.Add(2 * time.Second)
			w.stepResidentAngelJourney(h)
			if h.fight != nil {
				break
			}
		}
		if h.floor != earthBossFloor || h.fight == nil || h.fight.room.npc == nil {
			t.Errorf("resident failed to pass Gust or start the real boss: floor=%d pose=%d,%d pet=%d hp=%d returning=%t goal=%s", h.floor, h.x, h.y, h.pets.Battle, h.char.HP, h.aiActor.resident.returning, q.goal)
			return
		}

		// Force the fixture victory exactly as the original human NPC replay
		// does, then let the actual encounter callback issue its trophy.
		room := h.fight.room
		for _, f := range room.b.F {
			if f != nil && !f.Player {
				f.HP, f.KilledBy = 0, h.fight.slot
			}
		}
		w.resolveTurn(room)
		if h.fight != nil || h.floor != 159 || w.countItem(h, earthTrophy) != 1 || w.countItem(h, earthFang) >= teeth {
			t.Errorf("normal boss callback did not settle: floor=%d fang=%d trophy=%d", h.floor, w.countItem(h, earthFang), w.countItem(h, earthTrophy))
			return
		}

		// Verify settlement and the reward NPC separately from travel.
		w.placeOnFloor(h, carf.floor, carf.x+1, carf.y, h.dir)
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelJourney(h) || !h.eventDone(earthHunt) || w.countItem(h, earthTrophy) != 0 {
			t.Error("Carf did not accept the resident's trophy")
			return
		}
		count, err := db.AngelHeroCompletions(t.Context(), h.angelMissionActor())
		if err != nil || count != 1 {
			t.Errorf("Carf did not persist the resident's completion: %d, %v", count, err)
			return
		}
		for _, e := range []*entity{h, a} {
			w.placeOnFloor(e, reward.floor, reward.x+1, reward.y, e.dir)
			now = now.Add(2 * time.Second)
			if !w.stepResidentAngelJourney(e) {
				t.Errorf("resident %s did not claim the assigned reward", e.name)
			}
		}
		saved, err := db.FindAngelMission(t.Context(), h.angelMissionActor())
		if err != nil || !saved.HeroClaimed || !saved.AngelClaimed {
			t.Errorf("both claims should be persisted: %+v, %v", saved, err)
		}

		h.char.Level, h.char.Trans = 140, 5
		for _, bank := range [][]int{transNeedEvents, transSixEvents} {
			for _, flag := range bank {
				h.setEventDone(flag)
			}
		}
		elder := w.petFromEnemy(elderTemplate)
		elder.Level, elder.Owner, elder.Trans = 100, h.char.ID, 2
		w.addPet(h, elder)
		for range 15 {
			w.addItem(h.inv, w.newItem(w.game.Items[transShard]))
		}
		w.placeOnFloor(h, king.floor, king.x+1, king.y, h.dir)
		// Rebuild the roster from SQLite. Do not transfer the original entity,
		// its cached mission, items or the king into the new world.
		actor := h.angelMissionActor()
		w.saveAIActor(h)
		if !w.Flush(8 * time.Second) {
			t.Error("hero save did not drain")
			return
		}
		next := New(w.game, db, w.log, 1)
		defer close(next.fam.saves)
		defer close(next.saves)
		defer next.Flush(8 * time.Second)
		if err := next.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		next.EnableAIResidentExpeditions()
		profile := next.aiActors.profiles[aiCompanionProfiles+1]
		reloaded := next.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
		if reloaded == nil || reloaded.angelMissionActor() != actor || reloaded.char.Trans != 5 || next.countItem(reloaded, transShard) != 15 {
			t.Error("hero generation or requirements changed after reload")
			return
		}
		if count, err := next.angelHeroCompletions(reloaded); err != nil || count != 1 {
			t.Errorf("lost hero credit after reload: %d %v", count, err)
			return
		}
		npc := next.residentRebirthNPC(reloaded)
		if npc == nil || npc.floor != king.floor || npc.x != king.x || npc.y != king.y {
			t.Error("reloaded hero cannot reach the original sixth-rebirth check")
			return
		}
		if done, why := next.stepResidentRebirth(reloaded, npc); !done || reloaded.char.Trans != 6 || reloaded.char.Level != 1 || next.countItem(reloaded, transShard) != 0 {
			t.Errorf("native sixth rebirth did not settle after the resident's mission: done=%t reason=%q trans=%d level=%d",
				done, why, reloaded.char.Trans, reloaded.char.Level)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("isolated resident boss replay logged a panic")
	}
}

func TestResidentAngelMissionHuntsWithOwnParty(t *testing.T) {
	w, _ := residentEarthTestWorld(t)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 0
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profiles := w.aiActors.profiles[aiCompanionProfiles:]
		profiles[0].char.Level, profiles[0].char.EndEvents = 30, "4"
		profiles[1].char.Level, profiles[1].char.EndEvents = 100, "4,81,102"
		angel := w.placeAIActor(profiles[0], earthIsland, 24, 19)
		hero := w.placeAIActor(profiles[1], earthIsland, 24, 20)
		member := w.placeAIActor(profiles[2], earthIsland, 24, 21)
		if _, err := w.offerAngelMission(angel, hero, earthAngelMission); err != nil || !w.stepResidentAngelHandoff(angel) {
			t.Errorf("could not start the native assignment: %v", err)
			return
		}
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelHandoff(angel) {
			t.Error("could not transfer the assigned hero token")
			return
		}
		hero.setEventDone(earthReport)
		hero.setEventDone(earthMeal)
		hero.setEventNow(earthHunt)
		w.addItem(hero.inv, w.newItem(w.game.Items[earthAccessShell]))
		w.joinPartyMain(member, hero)
		if hero.party == nil || w.stepResidentAngelJourney(hero) {
			t.Error("a normal party must not be directed by the resident's task")
			return
		}
		w.leaveParty(hero, true)
		member.char.Level, member.char.HP = 140, -1
		member.aiActor.resident.intent.Goal = ""
		pet := w.petFromEnemy(w.game.Battle.Enemies[55])
		member.pets.Battle = w.addPet(member, pet)
		petHP := pet.HP
		pet.HP = 0
		if w.recruitResidentEarthFangPeer(hero) {
			t.Error("a resident with an incapacitated battle pet should be left to recover")
			return
		}
		pet.HP = petHP
		peerX, peerY := 0, 0
		for _, offset := range MOVE {
			x, y := hero.x+3*offset[0], hero.y+3*offset[1]
			if w.residentWalkable(member, x, y) && len(w.searchAIResidentPath(hero, hero.x, hero.y, aiWaypoint{x: x, y: y, radius: 1}, ViewRadius+4)) > 0 {
				peerX, peerY = x, y
				break
			}
		}
		if peerX == 0 {
			t.Error("fixture needs a walkable and reachable nearby tile")
			return
		}
		w.placeOnFloor(member, earthIsland, peerX, peerY, member.dir)
		if chebyshev(hero, member) <= 1 || !w.stepResidentAngelJourney(hero) || member.party != nil {
			t.Error("a healthy resident a few tiles away should be approached before being invited")
			return
		}
		for range 20 {
			now = now.Add(2 * time.Second)
			w.stepResidentAngelJourney(hero)
			if member.party != nil {
				break
			}
		}
		if member.party != hero.party || !residentOwnTeam(hero) || chebyshev(hero, member) > 1 || member.x != peerX || member.y != peerY {
			t.Errorf("the hero did not walk to the nearby resident through the native party path: hero=(%d,%d) peer=(%d,%d) distance=%d own team=%t same party=%t goal=%q", hero.x, hero.y, member.x, member.y, chebyshev(hero, member), residentOwnTeam(hero), hero.party == member.party, hero.aiActor.goal)
			return
		}
		w.Rules.EncounterRate = 4
		for step := 0; step < 45 && hero.fight == nil; step++ {
			now = now.Add(2 * time.Second)
			w.stepResidentAngelJourney(hero)
		}
		if hero.fight == nil || member.fight == nil || hero.fight.room != member.fight.room ||
			hero.fight.room.practiceArea == nil || hero.fight.room.practiceArea.Index != earthFangArea {
			t.Error("the owned party must enter the same native fang encounter")
			return
		}
		w.endBattle(hero.fight.room, 0)
		w.releaseCompanion(member.aiActor)
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelJourney(hero) || member.party != hero.party || !residentOwnTeam(hero) {
			t.Error("a recovered nearby resident should be able to rejoin the hunt")
			return
		}
		// Exercise the second trip from the safe town. Only this fixture
		// suppresses encounters while verifying the original doors and party movement.
		w.releaseCompanion(member.aiActor)
		w.Rules.EncounterRate = 0
		w.placeOnFloor(hero, earthCity, 21, 16, hero.dir)
		w.placeOnFloor(member, earthCity, 21, 17, member.dir)
		hero.inv[data.SlotArm] = w.newItem(w.game.Items[20303])
		hero.inv[data.SlotBody] = w.newItem(w.game.Items[20151])
		for range 3 {
			w.addItem(hero.inv, w.newItem(w.game.Items[1506]))
		}
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelJourney(hero) || hero.floor != earthCity || member.party != hero.party || !residentOwnTeam(hero) {
			t.Errorf("the hero should recruit in town before leaving: floor=%d goal=%q", hero.floor, hero.aiActor.goal)
			return
		}
		visitedApproach, renewedOnRoad := false, false
		for range 1600 {
			now = now.Add(2 * time.Second)
			w.stepResidentAngelJourney(hero)
			if hero.floor == earthApproach && !visitedApproach {
				visitedApproach = true
				approach := &fight{room: &battleRoom{}}
				if w.residentEscapesWildEncounter(hero, approach) {
					t.Error("automatic transit escape would dissolve the expedition on the native road")
					return
				}
				hero.aiActor.resident.returning = true
				if !w.residentEscapesWildEncounter(hero, approach) {
					t.Error("a retreat for treatment should still try to avoid road battles")
					return
				}
				hero.aiActor.resident.returning = false
			}
			if hero.floor == earthApproach && !renewedOnRoad && hero.aiActor.resident.destination.exitFloor == earthIsland {
				r := hero.aiActor.resident
				r.residentTeamUntil = now
				w.expireResidentTrainingTeam(hero, now)
				if !r.residentTeamUntil.After(now) || !residentOwnTeam(hero) {
					t.Error("a healthy expedition moving toward the native cave should continue after five minutes")
					return
				}
				renewedOnRoad = true
			}
			if hero.floor == earthIsland {
				break
			}
		}
		if !visitedApproach || !renewedOnRoad || hero.floor != earthIsland || member.floor != earthIsland || member.party != hero.party {
			t.Errorf("the party did not follow the original road into the island: hero floor=%d peer floor=%d goal=%q", hero.floor, member.floor, hero.aiActor.goal)
			return
		}
		hero.char.Elder, hero.char.HP, hero.char.Gold = 36, 1, 25000
		member.char.HP, member.char.Gold = 1, 25000
		w.addItem(hero.inv, w.newItem(w.game.Items[earthFang]))
		if !w.huntResidentEarthFangs(hero) || !hero.aiActor.resident.returning {
			t.Error("the injured leader should stop before the next encounter")
			return
		}
		w.expireResidentTrainingTeam(hero, now)
		if hero.floor != earthInn || member.floor != earthInn || member.party == nil || member.party != hero.party {
			t.Errorf("the native record point did not return the team together: hero floor=%d peer floor=%d", hero.floor, member.floor)
			return
		}
		for range 1300 {
			now = now.Add(2 * time.Second)
			w.expireResidentTrainingTeam(hero, now)
			w.stepResidentAngelClinic(hero)
			if !hero.aiActor.resident.returning {
				break
			}
		}
		if hero.floor != earthClinic || member.floor != earthClinic || member.party == nil || member.party != hero.party ||
			hero.char.HP == 1 || member.char.HP == 1 || hero.char.Gold >= 25000 || member.char.Gold >= 25000 || w.countItem(hero, earthFang) != 1 {
			t.Errorf("the retained team did not get individual treatment: floors=%d/%d health=%d/%d gold=%d/%d", hero.floor, member.floor, hero.char.HP, member.char.HP, hero.char.Gold, member.char.Gold)
			return
		}
		// Start the final handoff stage with five items so the assertion is
		// independent of the intentionally low native random drop rate.
		for range 4 {
			w.addItem(hero.inv, w.newItem(w.game.Items[earthFang]))
		}
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelJourney(hero) || hero.party != nil || member.party != nil || w.countItem(hero, earthFang) != 5 {
			t.Error("the managed party must release through native departure before the solo handoff")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("the party hunt caught a world panic")
	}
}

func TestResidentEarthFangPartyPatrol(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		now := w.now()
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profiles := w.aiActors.profiles[aiCompanionProfiles:]
		profiles[0].char.Level, profiles[0].char.HP = 140, -1
		profiles[1].char.Level, profiles[1].char.HP = 140, -1
		hero := w.placeAIActor(profiles[0], earthIsland, 24, 20)
		member := w.placeAIActor(profiles[1], earthIsland, 24, 19)
		hero.setEventNow(earthHunt)
		profiles[0].angelJourney, profiles[0].angelCombat = true, angelFangHunt
		bd := w.game.Battle
		area := bd.AreaAt(hero.floor, hero.x, hero.y)
		if area == nil || area.Index != earthFangArea {
			t.Error("fixture did not find the original fang encounter")
			return
		}
		w.attachCompanion(hero, member.aiActor)
		r := hero.aiActor.resident
		r.lastMoved, r.residentTeamUntil = now, now
		limit := now.Add(time.Minute)
		r.residentTeamTravelUntil = limit
		w.expireResidentTrainingTeam(hero, now)
		if r.residentTeamUntil != limit || member.party != hero.party || !residentOwnTeam(hero) {
			t.Error("cave patrol should retain the managed party up to its existing travel limit")
			return
		}

		ghost := bd.Enemies[1932]
		spec := battle.EnemySpec{Enemy: ghost, Temp: bd.Temps[ghost.TempNo], Level: ghost.LvMin}
		// Keep the encounter at turn zero even if the residents win surprise.
		hero.char.Luck = 5
		for _, enemyID := range []int{1932, earthFangEnemy} {
			enemy := bd.Enemies[enemyID]
			encounter := battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: enemy.LvMin}
			foe := battle.NewEnemy(encounter, battle.EnemySlot(0), bd.Skills, w.rnd)
			foe.HP, foe.MaxHP, foe.Atk = 100000, 100000, 10000
			w.startBattleEncounter(hero, []*battle.Fighter{foe}, nil, nil, area)
			if hero.fight == nil || member.fight == nil || w.residentEscapesWildEncounter(hero, hero.fight) {
				t.Errorf("the managed party should keep ordinary combat decisions against enemy %d", enemyID)
				return
			}
			player := hero.fight.b.F[hero.fight.slot]
			_, incoming, _, canFinish, _ := w.residentCombatTarget(hero, player, -1)
			if incoming*3 < player.HP*2 || canFinish {
				t.Errorf("enemy %d did not create a high-pressure encounter: incoming=%d hp=%d canFinish=%t", enemyID, incoming, player.HP, canFinish)
				return
			}
			w.aiBattleCommands(hero)
			if hero.fight.cmd == nil {
				t.Errorf("the party leader did not choose a command against enemy %d", enemyID)
				return
			}
			if enemyID == 1932 && hero.fight.cmd.Kind == battle.Escape {
				t.Error("the managed party leader should fight a Gusto-only encounter")
			}
			if wantHelp := enemyID == earthFangEnemy; hero.fight.room.help != wantHelp {
				t.Errorf("enemy %d: native battle help = %t, want %t", enemyID, hero.fight.room.help, wantHelp)
			}
			w.endBattle(hero.fight.room, 0)
		}

		r.lastMoved = limit
		w.expireResidentTrainingTeam(hero, limit)
		if hero.party != nil || member.party != nil {
			t.Error("recent movement cannot renew the patrol past its travel limit")
			return
		}
		w.startBattleEncounter(hero, []*battle.Fighter{battle.NewEnemy(spec, battle.EnemySlot(0), bd.Skills, w.rnd)}, nil, nil, area)
		if hero.fight == nil || !w.residentEscapesWildEncounter(hero, hero.fight) {
			t.Error("the solo resident should still skip ghost-only encounters")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("the cave patrol caught a world panic")
	}
}
