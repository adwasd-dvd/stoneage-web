package world

import (
	"strings"
	"testing"
	"time"
)

func TestGenouGuideByTrip(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "genou-guide", fishingVillage, 91, 90)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var resident *entity
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		resident = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 92, 90)
		if resident == nil {
			t.Error("missing resident")
			return
		}
		for _, e := range []*entity{w.players[id], resident} {
			e.char.Level, e.char.Gold, e.char.HP = 70, 30000, -1
			e.inv = &inventory{}
			e.setEventDone(4)
			w.addItem(e.inv, w.newItem(g.Items[13070]))
		}
	})
	if t.Failed() {
		return
	}

	// The same one-ticket inventory is short before Will and sufficient after.
	for _, tc := range []struct {
		name, question, want, omit string
		need                       int
	}{
		{"first", "玄黄洞窟怎么去？", "要备 2 枚卡坦羽毛", "已接威尔委托后", 2},
		{"onward", "四洞已接威尔委托，还要几枚羽毛？", "只需 1 枚卡坦羽毛", "2 枚卡坦羽毛", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w.Do(func() {
				for _, e := range []*entity{w.players[id], resident} {
					if tc.need == 1 {
						e.setEventNow(41)
					}
					for _, key := range []string{caveCampaignID, "quest:genou-cave"} {
						k := w.questKnowledgeFor(e, key)
						if k == nil || k.Caves == nil || len(k.Caves.Feathers) != 1 {
							t.Errorf("%s resident=%t: missing ticket requirement", key, isResident(e))
							continue
						}
						f := k.Caves.Feathers[0]
						if isResident(e) && key == "quest:genou-cave" && tc.need == 2 &&
							(k.Phase != "prepare" || k.Caves.Action != "" || !strings.Contains(k.summary(), "还缺羽毛")) {
							t.Error("first trip should show the shortage without a runnable step")
						}
						if f.Floor != 1400 || f.Have != 1 || f.Need != tc.need || k.Caves.Blocked != (tc.need == 2) {
							t.Errorf("%s resident=%t: floor=%d have=%d need=%d blocked=%t", key, isResident(e), f.Floor, f.Have, f.Need, k.Caves.Blocked)
						}
					}
				}
				if tc.need == 2 {
					r, now := resident.aiActor.resident, w.now()
					originalFees := r.nativeRouteFees
					defer func() { r.nativeRouteFees = originalFees }()
					r.nativeRouteFees = map[string]time.Time{genouDeathHoldKey: now.Add(time.Hour)}
					cash, bag := resident.char.Gold, resident.inv.String()
					k := w.questKnowledgeFor(resident, "quest:genou-cave")
					if k == nil || k.Caves == nil || !k.Caves.Blocked || len(k.Caves.Feathers) != 0 ||
						!strings.Contains(k.Next, "暂不补票") || strings.Contains(k.summary(), "还缺羽毛") {
						t.Error("protected first trip must explain the block without suggesting more tickets")
					}
					if cash != resident.char.Gold || bag != resident.inv.String() || !r.nativeRouteFees[genouDeathHoldKey].Equal(now.Add(time.Hour)) {
						t.Error("reading the guide changed assets or protection")
					}
				}
			})
			entry := gapEntry(t, w, client, id, caveCampaignID)
			if strings.Contains(entry.Purpose, tc.omit) {
				t.Error("campaign describes the wrong trip")
			}
			if tc.need == 2 {
				if !strings.Contains(entry.Purpose, "满 70 级") || entry.FillGold != 7500 || len(entry.FillItems) != 1 || !strings.Contains(entry.Reason, "羽毛") {
					t.Error("expected a one-ticket shortfall")
				}
			} else if entry.FillGold != 0 || len(entry.FillItems) != 0 || entry.Reason != "" {
				t.Error("onward ticket should suffice")
			}
			notes := (&AIActorBrain{}).residentGuideFor(actorObservation{Message: tc.question})
			if len(notes) == 0 {
				t.Fatal("missing public answer")
			}
			for _, phrase := range []string{"满 70 级", "未接威尔委托时", "已接威尔委托后"} {
				if !strings.Contains(notes[0].Text, phrase) {
					t.Errorf("answer missing %q", phrase)
				}
			}
			for _, phrase := range []string{"完成成人礼", "本人重新确认", "重登", tc.want} {
				if !strings.Contains(entry.Purpose, phrase) || !strings.Contains(notes[0].Text, phrase) {
					t.Errorf("catalogue and guide must both contain %q", phrase)
				}
			}
		})
	}
	w.Do(func() {
		e := w.players[id]
		e.setEventDone(41)
		e.setEventDone(42)
		if e.char.Gold != 30000 || w.residentQuestFeatherCount(e, genouPreflightTicket) != 1 {
			t.Error("viewing the guide changed the player's supplies")
		}
	})
	if entry := gapEntry(t, w, client, id, caveCampaignID); strings.Contains(entry.Purpose, "卡坦羽毛") {
		t.Error("completed Genou still requests tickets")
	}
}
