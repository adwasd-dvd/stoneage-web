package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestAgentLife(t *testing.T) {
	w, db, _ := setup(t)
	var key string
	var retired int64
	var personality residentDisposition
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Error(err)
			return
		}
		if err := w.EnablePersonalAgents(); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		w.reviewResidentLivelihood(e)
		key, retired, personality = p.key, e.char.ID, p.resident.disposition
		l := w.ensureResidentWorkLedger(e)
		a := w.offerPersonalPlan(e)
		if a == nil {
			t.Error("no initial choice")
			return
		}
		// A verified field win can become a skill. No invented win on flee,
		// no PvP result and no zero XP counted.
		room := &battleRoom{members: []*entity{e}}
		w.reflectPersonalBattle(e, room, true, false, 0)
		w.reflectPersonalBattle(e, room, false, false, 50)
		w.reflectPersonalBattle(e, &battleRoom{pvp: true}, true, false, 50)
		if l.Agent != nil {
			t.Error("spurious skill")
			return
		}
		for range 2 {
			w.reflectPersonalBattle(e, room, true, false, 9)
		}
		room.members = append(room.members, &entity{})
		w.reflectPersonalBattle(e, room, false, true, 0)
		if w.applyPersonalPlan(a, "keep") {
			t.Error("accepted old feedback")
		}
		l.Agent.Focus = "wealth"
		l.Resume = &residentWorkResume{Deadline: w.now().Add(time.Hour)}
		e.char.Gold = 9816
		if !w.replaceResidentCareer(e, 0) {
			t.Error("could not retire")
			return
		}
		if p.resident.disposition != personality || p.char.ID == retired || p.char.Level != 1 || p.char.Gold != 100 {
			t.Error("replacement identity or property")
		}
		fresh := w.placeAIActor(p, fishingVillage, 91, 90)
		q := w.offerPersonalPlan(fresh)
		if q == nil || q.observation.Experience.LifeReviews != 1 || q.observation.Experience.LastFailure != "team" || q.observation.Experience.SoloWins != 2 {
			t.Error("new life did not recall personal evidence")
			return
		}
		ranking := &[13]residentBid{{Goal: "team", Rate: 2}, {Goal: "train", Rate: 1.9}}
		w.preferPersonalPractice(fresh, ranking)
		if ranking[0].Goal != "train" || p.resident.workLedger.Agent.Lessons.SkillUses != 1 {
			t.Error("failed to apply learned solo practice after team loss")
		}
	})
	if t.Failed() {
		return
	}
	var current aiActorSave
	raw, err := db.GetKV(t.Context(), key)
	if err != nil || json.Unmarshal([]byte(raw), &current) != nil || current.WorkLedger == nil || current.WorkLedger.Agent == nil || current.WorkLedger.Agent.Lessons.TeamLoss != 1 || current.WorkLedger.Agent.Focus != "" || current.WorkLedger.Resume != nil || current.ScriptCheckpoint != nil {
		t.Error("new life did not persist just the lessons")
	}
}

func TestAgentTools(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "on")
		if err := w.EnablePersonalAgents(); err != nil {
			t.Error(err)
			return
		}
		l := w.ensureResidentWorkLedger(e)
		r := e.aiActor.resident
		r.intent = residentIntent{}
		r.returning = false
		a := w.offerPersonalPlan(e)
		if a == nil {
			t.Error("missing offer")
			return
		}
		if w.applyPersonalPlan(a, "wealth/pay/7500") || w.applyPersonalPlan(a, "keep") {
			t.Error("invented or reused tool")
		}
		a = w.offerPersonalPlan(e)
		*now = now.Add(time.Minute)
		if w.applyPersonalPlan(a, "keep") {
			t.Error("expired offer")
		}
		a = w.offerPersonalPlan(e)
		e.assistTask = &playerAssistTask{state: "running"}
		if w.applyPersonalPlan(a, "keep") || w.offerPersonalPlan(e) != nil {
			t.Error("STW lost ownership")
		}
		e.assistTask = nil
		l.Stack = append(l.Stack, residentWorkFrame{})
		if w.offerPersonalPlan(e) != nil {
			t.Error("detour stolen")
		}
		l.Stack = nil
		if b := w.offerPersonalPlan(e); !w.applyPersonalPlan(b, "keep") || w.applyPersonalPlan(b, "keep") {
			t.Error("one shot")
		}
	})
}

func TestAgentSupplyHandoff(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, _, _ := ledgerResident(t, w, "on")
		if err := w.EnablePersonalAgents(); err != nil {
			t.Error(err)
			return
		}
		w.ensureResidentWorkLedger(e)
		r := e.aiActor.resident
		e.char.Level = 110
		for _, bit := range []int{4, 63} {
			e.setEventDone(bit)
		}
		q := &activities.Script{ID: "stone-agent", Title: "涛之圣石", Category: "任务", Code: [][]string{{"activity", heroWaterStonePlan}}}
		w.aiActors.scripts[q.ID] = q
		w.startResidentScript(e, q)
		if a, _ := w.holdResidentAssist(e, proto.AssistTaskControl{ID: "other"}, "other"); a != nil {
			t.Error("second owner")
		}
		r.returning = true
		w.stepResidentScript(e)
		cp := r.scriptCheckpoint
		if cp == nil || r.script != nil || w.aiActors.activeScriptTrials != 0 {
			t.Error("not released")
			return
		}
		if w.resumeResidentScript(e) || r.scriptCheckpoint != cp {
			t.Error("lost cursor during return")
		}
		e.floor = 3000
		r.returning = false
		if w.resumeResidentScript(e) || r.scriptCheckpoint != cp {
			t.Error("missing supplies did not wait")
			return
		}
		for _, def := range g.Items {
			if playerFeatherFits(e, def, 1000) {
				w.addItem(e.inv, w.newItem(def))
				break
			}
		}
		w.aiActors.activeScriptTrials = 6
		if w.resumeResidentScript(e) || r.scriptCheckpoint != cp {
			t.Error("slot limit bypassed")
		}
		w.aiActors.activeScriptTrials = 0
		if !w.resumeResidentScript(e) || r.script == nil || r.script.script != q || r.scriptCheckpoint != nil || w.resumeResidentScript(e) || w.aiActors.activeScriptTrials != 1 {
			t.Error("same step not resumed exactly once")
		}
	})
}
