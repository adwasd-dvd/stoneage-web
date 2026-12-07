package world

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentPersonalityAssignmentAndLegacySave(t *testing.T) {
	mbti, zodiac, blood := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i := range 256 {
		p := newResidentPersonality("resident-" + strconv.Itoa(i))
		mbti[p.MBTI], zodiac[p.Zodiac], blood[p.BloodType] = true, true, true
	}
	if len(mbti) != 16 || len(zodiac) != 12 || len(blood) != 4 {
		t.Fatalf("labels lack variety: %d MBTI, %d zodiac, %d blood types", len(mbti), len(zodiac), len(blood))
	}
	w, db, _ := setup(t)
	w.Do(func() {
		ctx := t.Context()
		if err := w.LoadAIActors(ctx, 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		want := p.resident.disposition.Personality
		c := p.char
		c.Name = "改名后的居民"
		legacy := aiActorSave{Character: c, Disposition: &residentDisposition{Style: "经商", Risk: 4, Sociability: 1}}
		raw, err := json.Marshal(legacy)
		if err != nil {
			t.Error(err)
			return
		}
		if err := db.PutKV(ctx, p.key, string(raw)); err != nil {
			t.Error(err)
			return
		}
		if err := w.LoadAIActors(ctx, 1, 1); err != nil {
			t.Error(err)
			return
		}
		p = w.aiActors.profiles[aiCompanionProfiles]
		d := p.resident.disposition
		if d.Style != "经商" || d.Risk != 4 || d.Sociability != 1 || d.Personality != want {
			t.Errorf("legacy disposition was not preserved and backfilled: %+v", d)
		}
		e := w.placeAIActor(p, 2000, 65, 58)
		if e == nil {
			t.Error("could not place resident")
			return
		}
		if observed := w.actorObservation(e).Personality; observed == nil || *observed != want {
			t.Error("model observation did not include the resident personality")
		}
		if state := w.aiActorSnapshot(e, e.char); state.Disposition == nil || state.Disposition.Personality != want {
			t.Error("snapshot did not preserve the resident personality")
		}
	})
}

func TestResidentAgentChoosesByDispositionAndChangedConditions(t *testing.T) {
	for _, tc := range []struct{ style, goal string }{{"冲级", "train"}, {"养宠", "quest"}, {"结伴", "team"}} {
		profile := residentDisposition{Style: tc.style, Risk: 2, Sociability: 2}
		choices := []residentChoice{{goal: "train", value: 2.1}, {goal: "quest", value: 2}, {goal: "team", value: 2}}
		rankResidentChoices(profile, choices)
		chosen := choices[0]
		if chosen.goal != tc.goal {
			t.Errorf("%s selected %s, want %s", tc.style, chosen.goal, tc.goal)
		}
		choices = []residentChoice{{goal: "explore", value: 4}, {goal: "train", value: 1}, {goal: "quest", value: 1}, {goal: "team", value: 1}}
		rankResidentChoices(profile, choices)
		if choices[0].goal != "explore" {
			t.Errorf("%s ignored a substantially better option", tc.style)
		}
	}
}

func TestResidentContributionCapsAndDeduplication(t *testing.T) {
	now := time.Unix(120, 0)
	s := aiActorSave{}
	for i, key := range []string{"a", "b", "c", "d"} {
		want := 4
		if i == 3 {
			want = 0
		}
		if got := s.settleContribution("经济", key, 4, now); got != want {
			t.Fatalf("%s got %d, want %d", key, got, want)
		}
	}
	if got := s.settleContribution("经济", "a", 4, now.Add(2*time.Hour)); got != 0 {
		t.Fatal("same receipt was paid again after the hourly cap reset")
	}
	if got := s.settleContribution("经济", "d", 4, now.Add(2*time.Hour)); got != 4 {
		t.Fatal("a distinct action could not earn after the hourly cap reset")
	}
}

func TestResidentSharedScriptFailureSurvivesReload(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		const key = "test-script-evidence"
		if err := w.readResidentScriptEvidence(key); err != nil {
			t.Error(err)
			return
		}
		p, q := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		a := w.placeAIActor(p, fishingVillage, 67, 61)
		b := w.placeAIActor(q, fishingVillage, 67, 62)
		b.x, b.y = a.x, a.y
		program := &activities.Script{ID: "test", Code: [][]string{{"waitdlg", "窗口"}}}
		run := &residentScriptRun{residentScriptFrame: residentScriptFrame{script: program}, entryID: program.ID, entryFloor: a.floor}
		for range 2 {
			w.shareResidentScriptFailure(a, run, "等待 waitdlg 超时")
		}
		if w.residentScriptOnHold(program.ID, a.floor) {
			t.Error("one character cannot confirm its own report")
		}
		w.shareResidentScriptFailure(b, run, "等待 waitdlg 超时")
		barrier := make(chan struct{})
		w.saves <- func() { close(barrier) }
		<-barrier
		if err := w.readResidentScriptEvidence(key); err != nil || !w.residentScriptOnHold(program.ID, a.floor) {
			t.Errorf("confirmed evidence did not survive reload: %v", err)
		}
		if err := w.readResidentScriptEvidence(key + ":new-version"); err != nil || w.residentScriptOnHold(program.ID, a.floor) {
			t.Errorf("old evidence blocked a new script revision: %v", err)
		}
	})
}

func TestResidentGiftImprovesGearAndCommitsBothProfiles(t *testing.T) {
	w, db, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p, q := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		a := w.placeAIActor(p, fishingVillage, 67, 61)
		b := w.placeAIActor(q, fishingVillage, 67, 62)
		a.inv, b.inv = &inventory{}, &inventory{}
		a.fs, b.fs = a.fs|fsTrade, b.fs|fsTrade
		p.resident.disposition.Sociability = 4
		b.char.Gold = 0
		for _, slot := range []int{data.SlotDeco1, data.SlotDeco2, data.EquipSlots} {
			a.inv[slot] = w.newItem(game.Items[1206])
			a.inv[slot].Mods[data.ModDef] += 10
			if slot != data.EquipSlots {
				a.inv[slot].Mods[data.ModDef] += 20
			}
		}
		if !w.stepResidentGearExchange(a) || a.inv[data.EquipSlots] != nil ||
			b.inv[data.SlotDeco1] == nil && b.inv[data.SlotDeco2] == nil {
			t.Error("resident did not give its spare and receiver did not equip it")
			return
		}
		raw, err := db.GetKV(t.Context(), p.key)
		var saved aiActorSave
		if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved.TradeMerit == nil || saved.TradeMerit.Points != 3 ||
			saved.Contacts[q.key].Trades != 1 || q.resident.tradeMerit.Points != 0 {
			t.Error("gift score and relationship were not committed, or receiver was incorrectly rewarded")
		}
	})
}
