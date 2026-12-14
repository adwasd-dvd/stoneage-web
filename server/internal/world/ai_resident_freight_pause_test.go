package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentFreightPickupChangedAfterOffer(t *testing.T) {
	for _, reason := range []string{"保证金不足", "柜台暂不可用", "没有可获利", "持币接近上限", "体力不足", "位置接不上", "意外换图", "正在返村", "未能及时揽货"} {
		t.Run(reason, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				w.EnableResidentPacing()
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Fatal(err)
				}
				w.RecordAIHistory = true
				w.aiActors.scripts = map[string]*activities.Script{residentFreightScript.ID: &residentFreightScript}
				p := w.aiActors.profiles[aiCompanionProfiles]
				r := p.resident
				r.circuit = &samugirCircuit
				e := w.placeAIActor(p, samugirFreight.circuit.villageFloor, 63, 116)
				door := r.circuit.returnVillage[0]
				if reason == "位置接不上" {
					w.placeOnFloor(e, fishingOutskirts, door.x+1, door.y, 0)
				}
				e.char.Level, e.char.Gold, e.char.HP = 25, 1800, -1
				now := time.Unix(saEra+3700, 0)
				w.now = func() time.Time { return now }
				if !w.residentFreightScriptReady(e) {
					t.Fatal("expected initial freight offer")
				}
				w.observeResidentWorkLedger(e) // Establish the baseline before the script starts.
				w.startResidentScript(e, &residentFreightScript)
				if r.script == nil {
					t.Fatal("missing script")
				}
				r.intent = residentIntent{Goal: "freight", Until: now.Add(time.Minute)}
				w.observeResidentWorkLedger(e)
				stats := &w.aiActors.workLedgerStats
				failed, blocks := stats.Failed, stats.Blocks
				switch reason {
				case "保证金不足":
					e.char.Gold = w.residentCashReserve(e)
				case "柜台暂不可用":
					w.freightClerk(&fishingFreight).sprite = timeManHidden
				case "没有可获利":
					// Remove the express product while keeping the counter available.
					clerk := w.freightClerk(&samugirFreight)
					clone := *clerk.npc
					clone.Arg = "EXPRESS"
					clerk.npc = &clone
				case "持币接近上限":
					e.char.Gold = maxGold(e.char.Trans) - 1
				case "体力不足":
					e.char.HP = 1
				case "位置接不上":
					w.placeOnFloor(e, fishingOutskirts, door.x+19, door.y, 0)
				case "意外换图":
					w.placeOnFloor(e, fishingVillage, 91, 90, 0)
				case "正在返村":
					r.returning = true
				case "未能及时揽货":
					now = now.Add(residentFreightPickupWindow)
				}
				gold := e.char.Gold
				if reason != "未能及时揽货" && reason != "意外换图" {
					if source, _, _, why := w.residentPickupOffer(e, true); source != nil || !strings.Contains(why, reason) {
						t.Fatalf("offer still available or wrong reason: %s", why)
					}
				}
				w.stepResidentScript(e)
				entry := r.workLedger.find(residentTierShort, "script:"+residentFreightScript.ID)
				if entry == nil || entry.Status != residentWorkPaused || entry.Failures != 0 {
					t.Errorf("expected paused work: %+v", entry)
				}
				if stats.Failed != failed || stats.Blocks != blocks {
					t.Error("uncollected cargo charged as a failure or block")
				}
				if !historyHas(e, "脚本暂停", reason) || r.script != nil || residentHasFreight(e) || e.char.Gold != gold || w.aiActors.activeScriptTrials != 0 || r.intent.Goal != "" || !r.nextIntent.IsZero() {
					t.Errorf("pause did not release intent and slot without payment: %s", reason)
				}
				if r.scriptExperience[residentFreightScript.ID].Seconds != 0 {
					t.Error("pickup counted as a completed delivery")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
