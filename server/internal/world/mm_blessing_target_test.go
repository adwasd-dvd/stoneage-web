package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestMMCampaignBlessingTarget(t *testing.T) {
	for _, mode := range []string{"original", "fourth", "walk", "remainder", "legacy", "ambiguous", "replaced", "owner"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			loadSealLibrary(t, w, true)
			king := transNPC(t, w)
			en := petEnemy(t, g, 2)
			w.Do(func() {
				w.aiActors.nextTick = w.now().Add(time.Hour)
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.suspended = false
				w.EnableFixedResidentLevelingCampaign()
				e := w.placeAIActor(p, spiritKingFloor, king.x+1, king.y)
				e.char.Level, e.char.Points = MaxLevel, 0
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.inv, e.pets = &inventory{}, parsePets("")
				target := w.petFromEnemy(en)
				target.Owner, target.Level, target.VariableAI = e.char.ID, MaxLevel, 10000
				other := *target
				other.Str++
				e.pets.Pets[2], e.pets.Pets[3] = target, &other
				e.pets.Battle, e.pets.Ride = 2, 3
				if mode != "legacy" {
					w.EnableMMTrainingCampaign()
					if p.mmTarget != target || p.mmBinding == nil {
						t.Error("initial pair did not designate original battle pet")
						return
					}
				}
				m := w.petFromEnemy(g.Battle.Enemies[1479])
				m.Owner, m.Level, m.LimitLevel, m.Alloc = e.char.ID, 79, 79, [4]int{50, 50, 50, 50}
				e.pets.Pets[1], e.pets.Pets[2], e.pets.Pets[3] = m, &other, target
				e.pets.Battle, e.pets.Ride = 2, -1
				for _, flag := range []int{4, 69, 70, 39, 40, 42, 46} {
					e.setEventDone(flag)
				}
				clone := *target
				switch mode {
				case "ambiguous":
					e.pets.Pool = []*Pet{&clone}
				case "replaced":
					e.pets.Pets[3] = &clone
				case "owner":
					target.Owner++
				}
				w.removeAIActor(p)
			})
			if t.Failed() || w.Panics() != 0 || !w.Flush(8*time.Second) {
				t.Fatal("incomplete MM79 save")
			}

			n := New(g, db, w.log, 1)
			defer close(n.saves)
			defer close(n.fam.saves)
			defer n.Flush(8 * time.Second)
			if err := n.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			n.EnableAIResidentExpeditions()
			n.EnableFixedResidentLevelingCampaign()
			n.EnableMMTrainingCampaign()
			if _, err := n.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
				t.Fatal(err)
			}
			p := n.aiActors.profiles[aiCompanionProfiles]
			e := n.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
			m, other, target := e.pets.Pets[1], e.pets.Pets[2], e.pets.Pets[3]
			if m == nil || target == nil || other == nil || e.pets.Battle != 2 || n.residentPetBlessing(e) != nil {
				t.Fatal("lost pets or accepted current battle pet")
			}
			if mode != "original" && mode != "fourth" && mode != "walk" && mode != "remainder" {
				if !n.pauseUnboundMM(e) {
					t.Fatal("uncertain target must pause before attempting a paid leg")
				}
				if p.mmTarget != nil || !n.resumeMMBlessing(e) || p.goal != mmBindingPaused || e.pets.Battle != 2 ||
					n.marefia(e, 0) != m || e.char.Trans != 0 || target.Trans != 0 || other.Trans != 0 {
					t.Fatal("uncertain identity did not pause safely")
				}
				return
			}
			if p.mmTarget != target || !n.residentPetSlotProtected(e, 3) {
				t.Fatal("original veteran not restored and protected")
			}
			if !n.resumeMMBlessing(e) || e.pets.Battle != 3 {
				t.Fatal("did not select original veteran")
			}
			if mode == "original" {
				site := mmFourthSite()
				d := n.importedAssistRoutes[site.walk]
				if d.script == nil || !n.marefiaRouteReady(e, site.walk, 5106, 30004) || d.script.Destination.At[0] != site.anchor.x || d.script.Destination.At[1] != site.anchor.y || d.script.IncludesFloor(30005) {
					t.Fatal("unsafe fourth floor route")
				}
				at := *e
				at.floor, at.x, at.y = site.floor, site.anchor.x, site.anchor.y
				landing := *e
				landing.floor, landing.x, landing.y = site.village, site.x, site.y
				if !n.mmFourthPrefix(&landing, d, mmFinalWalk) || n.mmFourthPrefix(&landing, d, mmRedWalk) ||
					n.mmFourthPrefix(&landing, n.importedAssistRoutes[mmFinalWalk], mmFourthWalk) {
					t.Fatal("fourth floor is only a stop on the final leg")
				}
				landing.floor = 30006
				if n.mmFourthPrefix(&landing, d, mmFinalWalk) {
					t.Fatal("past the stop")
				}
				area := g.Battle.AreaAt(at.floor, at.x, at.y)
				if area == nil || area.Index != site.area || !mmPracticeFloor(&at) || !mmPracticeWalk(site.walk) {
					t.Fatal("missing fourth floor practice")
				}
				at.aiActor = nil
				if mmPracticeFloor(&at) || mmFinalPracticeFloor(&at) {
					t.Fatal("automatic fallback for human")
				}
			}
			if mode == "remainder" {
				n.placeOnFloor(e, fishingVillage, 65, 58, 0)
				n.EnableMMRejectedNecklaceCleanup()
				n.EnableMMBlessingResidue()
				n.aiActors.mmReplayBatch = true
				m.Level, m.LimitLevel, m.HP, m.Alloc = 70, 70, 100, [4]int{50, 49, 26, 50}
				it := &Item{ID: 19626, Pile: 1}
				e.inv[data.EquipSlots] = it
				if n.mmBlockingStone(e, m, 19626) {
					t.Fatal("ordinary run authorized capped water")
				}
				n.aiActors.mmRecoverBlocked = true
				if !n.mmBlockingStone(e, m, 19626) {
					t.Fatal("explicit replay cannot reach fire")
				}
				it.QuestReward = true
				if n.mmBlockingStone(e, m, 19626) {
					t.Fatal("used a reward")
				}
				it.QuestReward = false
				p.resident.listedSince = map[*Item]time.Time{it: n.now()}
				if n.mmBlockingStone(e, m, 19626) {
					t.Fatal("used a listing")
				}
				delete(p.resident.listedSince, it)
				e.pets.Battle = 2
				if n.mmBlockingStone(e, m, 19626) {
					t.Fatal("wrong escort")
				}
				return
			}
			if mode == "fourth" {
				site := mmFourthSite()
				// The backup stop must return the same pair through the
				// recorded village, never an unrelated home or a paid leg.
				cash := e.char.Gold
				n.placeOnFloor(e, site.floor, site.anchor.x, site.anchor.y, 0)
				e.char.Elder, e.char.Hometown = -1, 0
				if n.resumeMMBlessing(e) || e.floor != site.floor {
					t.Fatal("returned to unrelated record point")
				}
				e.char.Hometown = 1
				if !n.resumeMMBlessing(e) || e.floor != fishingElderHouse || e.char.Gold != cash ||
					e.pets.Battle != 3 || n.marefia(e, 0) != m || target.Trans != 0 || e.char.Trans != 0 {
					t.Fatal("failed fourth-floor handoff", e.floor, p.goal)
				}
				return
			}
			if mode == "walk" {
				r := p.resident
				n.placeOnFloor(e, 5000, 57, 24, 0)
				n.healPets(e)
				cash := e.char.Gold
				if n.resumeMMBlessing(e) {
					t.Fatal("hijacked unrelated arrival")
				}
				const route = "giiru-forde-training"
				r.nativeRouteID = route
				e.char.HP = 1
				if n.resumeMMBlessing(e) {
					t.Fatal("critically injured traveller")
				}
				e.char.HP = -1
				n.aiActors.activeScriptTrials = 6
				if n.resumeMMBlessing(e) {
					t.Fatal("full roster")
				}
				n.aiActors.activeScriptTrials = 0
				r.nativeRouteFees = map[string]time.Time{petCaveHoldPrefix + "dark-cave-upper": n.now().Add(time.Minute)}
				if n.resumeMMBlessing(e) {
					t.Fatal("ignored defeat cooldown")
				}
				r.nativeRouteFees = nil
				p.mmCareOnly = true
				if n.resumeMMBlessing(e) {
					t.Fatal("care-only route")
				}
				p.mmCareOnly = false
				if e.char.Gold != cash || r.nativeRouteID != route || r.script != nil {
					t.Fatal("refusal changed route or cash")
				}
				if !n.resumeMMBlessing(e) || r.script == nil || r.script.cavePets == nil || r.nativeRouteID != "" ||
					e.char.Gold != cash || target.Trans != 0 || e.char.Trans != 0 || e.pets.Battle != 3 || n.marefia(e, 0) != m {
					t.Fatal("failed to hand off original pair on foot", p.goal)
				}
				return
			}
			// Re-evaluate the village after treatment with the same original pair.
			key := petCaveHoldPrefix + "dark-cave-upper"
			floor, x, y, dir := e.floor, e.x, e.y, e.dir
			n.placeOnFloor(e, fishingVillage, 66, 82, 0)
			n.healPets(e)
			cash := e.char.Gold
			p.resident.nativeRouteFees = map[string]time.Time{key: n.now().Add(residentScriptDeathHold)}
			prevHP := e.char.HP
			e.char.HP = 0
			if n.resumeMMBlessing(e) {
				t.Fatal("unconscious owner")
			}
			e.char.HP = -1 // native recovery stores a fully healed player as -1
			if n.mmCavePriority(e) || !n.resumeMMBlessing(e) || e.char.Gold != cash || e.pets.Battle != 3 || n.marefia(e, 0) != m {
				t.Fatal("lost post-clinic cave hold", p.goal)
			}
			p.resident.nativeRouteFees[key] = n.now()
			if n.resumeMMBlessing(e) || e.char.Gold != cash {
				t.Fatal("stale cave hold or auto-purchase at expiry")
			}
			delete(p.resident.nativeRouteFees, key)
			if !n.mmCavePriority(e) || e.char.Gold != cash {
				t.Fatal("qualified pair not retained after cooldown")
			}
			p.mmCareOnly = true
			if n.mmCavePriority(e) {
				t.Fatal("care-only cave priority")
			}
			p.mmCareOnly = false
			if !n.deferIslandForMM(e, heroFireStonePlan) || n.deferIslandForMM(e, "dark-cave-entry") {
				t.Fatal("fresh diversion or blocked cave")
			}
			p.resident.nativeRouteFees[heroEntryFareKey] = n.now().Add(time.Minute)
			if n.deferIslandForMM(e, heroFireStonePlan) {
				t.Fatal("interrupted paid island handoff")
			}
			delete(p.resident.nativeRouteFees, heroEntryFareKey)
			e.char.Gold = 50000
			for _, level := range []int{35, 55} {
				m.Level, m.LimitLevel = level, level+5
				for _, floor := range []int{fishingElderHouse, fishingClinic, 1000} {
					at := *e
					at.floor = floor
					if !n.deferIslandForMM(&at, "hero-shell") || n.deferTrainingForMM(&at) {
						t.Fatal("lost MM at village door", floor)
					}
				}
				if !n.deferIslandForMM(e, "hero-island-entry") || !n.deferIslandForMM(e, heroWaterStonePlan) || n.deferTrainingForMM(e) {
					t.Fatal("fresh island trip while still training MM", level)
				}
				p.resident.nativeRouteFees[heroEntryFareKey] = n.now().Add(time.Hour)
				if n.deferIslandForMM(e, "hero-island-entry") {
					t.Fatal("lost existing island trip")
				}
				delete(p.resident.nativeRouteFees, heroEntryFareKey)
			}
			m.LimitLevel = 79
			for _, level := range []int{76, 79} {
				m.Level = level
				if !n.deferTrainingForMM(e) || n.residentTrainingTransportReady(e) {
					t.Fatal("unrelated training departure while funded", level)
				}
				p.mmCareOnly = true
				if n.deferTrainingForMM(e) != (level < 79) {
					t.Fatal("care-only stopped at wrong level", level)
				}
				p.mmCareOnly = false
				p.mmPracticeOnly = true
				if n.deferTrainingForMM(e) {
					t.Fatal("practice only")
				}
				p.mmPracticeOnly = false
				m.Alloc[1]--
				if n.deferTrainingForMM(e) {
					t.Fatal("premature priority")
				}
				m.Alloc[1]++
				p.resident.nativeRouteFees[heroEntryFareKey] = n.now().Add(time.Minute)
				if n.deferTrainingForMM(e) {
					t.Fatal("paid island departure")
				}
				delete(p.resident.nativeRouteFees, heroEntryFareKey)
			}
			e.char.Gold = 0
			if n.deferTrainingForMM(e) {
				t.Fatal("missing travel budget")
			}
			e.char.Gold = cash
			e.char.HP = prevHP
			n.placeOnFloor(e, floor, x, y, dir)
			m.Alloc[3]--
			if n.residentPetBlessing(e) != nil {
				t.Fatal("premature blessing without full stones")
			}
			m.Alloc[3]++
			slot := data.EquipSlots
			e.inv[slot] = &Item{ID: 19628, Pile: 1}
			if n.residentPetBlessing(e) != nil {
				t.Fatal("implicit residue loss")
			}
			n.EnableMMTrialBatch()
			if n.aiActors.mmReplayBatch {
				t.Fatal("batch without residue permission")
			}
			n.EnableMMBlessingResidue()
			if n.residentPetBlessing(e) == nil {
				t.Fatal("ordinary single remainder rejected")
			}
			for _, it := range []*Item{{ID: 19628}, {ID: 19626, Pile: 2}, {ID: 19626, QuestReward: true}, {ID: 19629}, {ID: 19674}} {
				e.inv[slot+1] = it
				if n.residentPetBlessing(e) != nil {
					t.Fatal("accepted protected inventory", it.ID)
				}
			}
			e.inv[slot+1] = nil
			savedBag := *e.inv
			n.EnableMMTrialBatch()
			if n.aiActors.mmReplayBatch != mmTrialBuild {
				t.Fatal("trial build gate")
			}
			n.aiActors.mmReplayBatch = true
			if p.resident.listedSince == nil {
				p.resident.listedSince = make(map[*Item]time.Time)
			}
			p.resident.listedSince[e.inv[slot]] = n.now()
			if n.residentPetBlessing(e) != nil {
				t.Fatal("listed raw stone")
			}
			delete(p.resident.listedSince, e.inv[slot])
			for i := 1; i <= 12; i++ {
				e.inv[slot+i] = &Item{ID: 19628, Pile: 1}
				if (n.residentPetBlessing(e) != nil) != (i < 12) {
					t.Fatal("replay batch bound", i+1)
				}
			}
			*e.inv = savedBag
			for _, it := range []*Item{{ID: 19626, Pile: 2}, {ID: 19626, QuestReward: true}, {ID: 19674}} {
				e.inv[slot+1] = it
				if n.residentPetBlessing(e) != nil {
					t.Fatal("replay accepted protected inventory", it.ID)
				}
			}
			*e.inv = savedBag
			n.aiActors.mmReplayBatch = false
			p.mmCareOnly = true
			if n.residentPetBlessing(e) != nil {
				t.Fatal("care-only authorized remainder")
			}
			p.mmCareOnly = false
			n.chooseResidentIntent(e)
			bid := residentSelectedBid(p.resident.intent)
			if bid.blessing == nil || bid.blessing.target != target || bid.blessing.mm != m {
				t.Fatal("missing selected pair")
			}
			clone := *target
			e.pets.Pool = []*Pet{&clone}
			if n.stepPetBlessing(e, bid) || target.Trans != 0 || other.Trans != 0 || n.marefia(e, 0) != m || e.char.Trans != 0 {
				t.Fatal("confirmed an ambiguous target")
			}
			e.pets.Pool = nil
			if !n.stepPetBlessing(e, bid) || e.inv[slot] != nil || target.Trans != 1 || target.Level != 1 || other.Trans != 0 ||
				e.pets.Pets[1] != nil || e.pets.Pets[3] != target || !e.eventNow(71) || e.char.Level != MaxLevel || e.char.Trans != 0 ||
				p.mmBinding != nil || p.mmTarget != nil {
				t.Fatal("unexpected exchange")
			}
		})
	}
}
