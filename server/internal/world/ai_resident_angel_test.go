package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentAngelMissionInvitesAndTransfersBoundToken(t *testing.T) {
	w, db, game := setup(t)
	w.Do(func() {
		local := *game
		local.AngelMissions = map[int]data.AngelMission{
			1: {ID: 1, MinLevel: 100, Required: []int{4, 81}, Limit: 48 * time.Hour},
			2: {ID: 2, MinLevel: 100, Required: []int{4, 82}, Limit: 48 * time.Hour},
		}
		w.game = &local
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		historyClock := w.now
		defer func() { w.now = historyClock }()
		now := w.started.Add(59 * time.Second)
		w.now = func() time.Time { return now }
		w.Rules.AngelPlayerMin, w.Rules.AngelPlayerTime = 1, 0

		angelProfile, heroProfile := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		a := w.placeAIActor(angelProfile, fishingVillage, 67, 61)
		h := w.placeAIActor(heroProfile, fishingVillage, 67, 62)
		a.inv, h.inv = &inventory{}, &inventory{}
		a.char.Level, a.char.Points, a.char.EndEvents = 30, 2, "4"
		h.char.Level, h.char.EndEvents = 100, "4,81"
		w.saveAIActor(a)
		w.saveAIActor(h)
		w.tickAngelSummons()
		if w.residentAngelReady {
			t.Error("resident invitation opened before the native startup delay")
		}
		now = now.Add(time.Second)
		w.tickAngelSummons()
		if !w.residentAngelReady || w.angelReady || w.residentAngelNext.Sub(now) != 100*time.Minute {
			t.Error("expected a due resident opportunity without a human summons")
		}
		find := func() store.AngelMission {
			m, err := db.FindAngelMission(t.Context(), a.angelMissionActor())
			if err != nil {
				t.Error(err)
			}
			return m
		}
		w.distributeResidentPoints(a, 1, 30)
		if m := find(); m.ID != 0 || a.char.Points != 1 {
			t.Errorf("allocation before the last point triggered a summons: %+v", m)
		}
		var m store.AngelMission
		for range 32 {
			a.char.Points = 1
			w.distributeResidentPoints(a, 1, 30)
			m = find()
			if m.ID != 0 {
				break
			}
		}
		if m.State != store.AngelMissionOffered || m.Mission != 1 || m.Hero() != h.angelMissionActor() || w.residentAngelReady {
			t.Errorf("a resident did not invite the eligible hero: %+v", m)
			return
		}
		if !w.stepResidentAngelHandoff(a) {
			t.Error("resident did not answer the invitation")
			return
		}
		if got := find(); got.State != store.AngelMissionActive || got.Deadline != now.Add(48*time.Hour).Unix() {
			t.Errorf("native window did not activate its mission: %+v", got)
			return
		}
		tokenSlot := residentHeroTokenSlot(a, m.ID)
		if tokenSlot < 0 || w.passCheck(h, "HERO_I_NOW=1") {
			t.Error("the hero token should initially be carried by the angel")
			return
		}
		for i := data.EquipSlots; i < len(h.inv); i++ {
			h.inv[i] = &Item{ID: 2414}
		}
		w.placeOnFloor(a, 1006, 20, 20, a.dir)
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelHandoff(a) || a.floor != h.floor || chebyshev(a, h) != 0 {
			t.Error("the resident did not use the native token to reach its counterpart")
			return
		}
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelHandoff(a) || chebyshev(a, h) != 1 {
			t.Error("the resident did not walk off the token landing tile before trade")
			return
		}
		now = now.Add(2 * time.Second)
		if w.stepResidentAngelHandoff(a) || residentHeroTokenSlot(a, m.ID) != tokenSlot || residentHeroTokenSlot(h, m.ID) >= 0 {
			t.Error("a full hero bag must leave both inventories unchanged")
			return
		}

		x, y := a.x, a.y
		w.removeAIActor(angelProfile)
		a = w.placeAIActor(angelProfile, fishingVillage, x, y)
		if a == nil || !angelProfile.angelHandoff {
			t.Error("the persisted handoff did not resume on login")
			return
		}
		h.inv[data.EquipSlots] = nil
		now = now.Add(2 * time.Second)
		if !w.stepResidentAngelHandoff(a) || residentHeroTokenSlot(a, m.ID) >= 0 ||
			!w.passCheck(h, "HERO_I_NOW=1") || !w.passCheck(a, "ANGEL_I_NOW=1") {
			t.Error("native trade did not hand off the bound token and preserve the angel token")
			return
		}
		h.aiActor.resident.livelihood = &residentLivelihood{Generation: 1, Started: now}
		if w.replaceResidentCareer(h, -10000) || h.aiActor.entity != h {
			t.Error("the active assignment must protect the resident from career replacement")
			return
		}
		if w.residentAngelMissionPending(h, now.Add(49*time.Hour)) {
			t.Error("an elapsed mission deadline must no longer prevent retirement")
		}
		for _, p := range []*entity{a, h} {
			raw, err := db.GetKV(t.Context(), p.aiActor.key)
			var saved aiActorSave
			if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved.Items != p.inv.String() {
				t.Errorf("transfer did not persist the %s bag: %v", p.name, err)
			}
		}
	})
	if panics := w.Panics(); panics != 0 {
		t.Fatalf("isolated world caught %d panics", panics)
	}
}
