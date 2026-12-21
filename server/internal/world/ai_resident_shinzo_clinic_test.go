package world

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Start after party release, with no local medicine. Exercise the native
// record point, nurse, shop, outbound flight, amulet and cave gate.
func TestResidentMMShinzoClinic(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires the Shinzo walks")
	}
	for _, mode := range []string{"defeat", "victory", "separated"} {
		t.Run(mode, func(t *testing.T) {
			w, _, g := trainingCampaignTestWorld(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
					t.Error(err)
					return
				}
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.EnableFixedResidentLevelingCampaign()
				w.EnableMMTrainingCampaign()
				w.Rules.EncounterRate = 0
				clock := w.now
				now := clock()
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				w.aiActors.nextTick = now.Add(time.Hour)
				floor, item, key := 30605, 19622, shinzoBeadCare
				if mode == "victory" {
					floor, item, key = 30607, 19623, shinzoJadeCare
				}
				place := func(i int) *entity {
					e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+i], floor, 7, 10)
					e.aiActor.mmCareOnly = true
					e.char.Level, e.char.Elder, e.char.Hometown = MaxLevel, -1, 1
					e.char.HP, e.char.MP, e.char.Gold = 1, 0, 50000
					e.setEventDone(4)
					for _, id := range transNeedEvents {
						e.setEventDone(id)
					}
					e.setEventNow(69)
					w.awardResidentMilestone(e, shinzoPrepared, 0)
					e.inv = &inventory{}
					w.addItem(e.inv, w.newItem(g.Items[19622]))
					return e
				}
				e := place(0)
				if mode != "victory" {
					place(2)
				} else if !w.prepareShinzoParty(e) || e.floor != 30607 ||
					w.hasItem(e, 19622) || w.countItem(e, 19623) != 1 {
					t.Error("victory must exchange for jade before any recall")
					return
				}
				back := w.playerFeatherOfferAt(e, fishingVillage, fishingVillage)
				out := w.playerFeatherOfferAt(e, fishingVillage, 5000)
				if back.shop == nil || out.shop == nil {
					t.Error("missing native travel tickets")
					return
				}
				if !w.prepareShinzoParty(e) || e.floor != floor || w.countItem(e, item) != 1 {
					t.Error("recalled without a return ticket")
					return
				}
				w.addItem(e.inv, w.newItem(back.good.def))
				e.char.Gold = 0
				if !w.prepareShinzoParty(e) || e.floor != floor || e.char.Gold != 0 {
					t.Error("unfunded return")
					return
				}
				e.char.Gold = 50000
				if mode == "separated" {
					// The server returned one holder after defeat, before the
					// ordinary emergency return could issue a receipt.
					w.placeOnFloor(e, fishingElderHouse, 7, 7, 0)
					if w.shinzoReentry(e) != "" {
						t.Error("unexpected return receipt")
					}
					if !w.prepareShinzoParty(e) || w.shinzoReentry(e) != key || e.char.Gold != 50000 {
						t.Error("lost separated holder", e.floor)
						return
					}
					w.placeOnFloor(e, fishingVillage, 66, 82, 0)
				} else if !w.prepareShinzoParty(e) || e.floor != fishingElderHouse || e.char.HP != 1 ||
					w.countItem(e, item) != 1 || w.shinzoReentry(e) != key {
					t.Error("did not preserve the quest and damage through native recall", e.floor, e.aiActor.goal)
					return
				}
				treated, flew, amulet := false, false, false
				for range 4000 {
					e.stepTokens = StepBurst
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
					w.stepAIResident(e)
					if e.floor == fishingClinic && !w.shinzoNeedsClinic(e) {
						treated = true
					}
					if e.floor == 5000 {
						flew = true
					}
					amulet = amulet || w.hasItem(e, 19621)
					if e.fight != nil || flew && !treated {
						t.Error("unexpected fight or departure before treatment")
						return
					}
					if item == 19622 && e.floor == 30602 || item == 19623 && e.eventNow(70) {
						break
					}
				}
				_, paid := e.aiActor.resident.milestones[key+":ticket"]
				if !treated || !flew || !amulet || !paid || e.char.Gold >= 50000-out.good.price || e.floor != 30602 ||
					w.countItem(e, back.good.def.ID) != 1 || w.hasItem(e, 19621) || w.hasItem(e, out.good.def.ID) {
					t.Errorf("missing clinic or paid reentry treated=%t flew=%t amulet=%t paid=%t floor=%d gold=%d goal=%s", treated, flew, amulet, paid, e.floor, e.char.Gold, e.aiActor.goal)
					return
				}
				if item == 19623 {
					if !e.eventNow(70) || w.hasItem(e, 19622) || w.hasItem(e, 19623) {
						t.Error("jade did not reach Shinzo")
					}
					return
				}
				if w.countItem(e, 19622) != 1 || w.hasItem(e, 19623) {
					t.Error("bead was lost or duplicated")
				}
				// A second defeat in the same phase cannot trigger a paid loop.
				for i := 0; i < 500 && e.aiActor.resident.sharedAssist != nil; i++ {
					e.stepTokens = StepBurst
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
					w.stepResidentSharedAssist(e)
				}
				if w.shinzoLeg(e) != shinzoBoss {
					t.Error("held bead did not select the boss route")
					return
				}
				w.placeOnFloor(e, 30605, 7, 10, 0)
				e.char.HP = 1
				cash := e.char.Gold
				if !w.recallShinzoPatient(e) || e.floor != 30605 || e.char.Gold != cash || w.countItem(e, 19622) != 1 {
					t.Error("repeated an unchanged return")
				}
				w.placeOnFloor(e, fishingVillage, 66, 82, 0)
				e.char.HP, e.char.MP = w.maxHPMP(e)
				w.healPets(e)
				now = now.Add(time.Hour)
				if !w.prepareShinzoParty(e) || !strings.Contains(e.aiActor.goal, "回诊补票已用") || e.char.Gold != cash || w.countItem(e, 19622) != 1 {
					t.Error("missing paid stop", e.aiActor.goal)
				}
			})
			if w.Panics() != 0 || !w.Flush(8*time.Second) {
				t.Fatal("Shinzo clinic replay failed")
			}
		})
	}
}
