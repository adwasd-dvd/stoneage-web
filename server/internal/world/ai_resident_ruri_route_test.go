package world

import (
	"fmt"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentRuriRouteFromIsland(t *testing.T) {
	// All distinct positions in jaruga/event/ruri03 NpcWarp. The same
	// quest can resume on the island after another traveler moved Ibu.
	for _, at := range []activities.Point{
		{}, {158, 1005}, {215, 1017}, {198, 1001}, {186, 1032},
		{173, 1008}, {99, 1085}, {115, 1011}, {218, 953},
	} {
		x, y, item, name := 307, 887, 2699, "necklace"
		if at != (activities.Point{}) {
			x, y, item, name = 308, 886, 2698, fmt.Sprintf("diary_%d_%d", at[0], at[1])
		}
		t.Run(name, func(t *testing.T) { checkResidentRuriFrom(t, x, y, item, at, 600) })
	}
	t.Run("house", func(t *testing.T) { checkResidentRuriFrom(t, 232, 963, 2699, activities.Point{}, 55) })
	t.Run("nearby", func(t *testing.T) { checkResidentRuriFrom(t, 99, 1083, 2698, activities.Point{99, 1085}, 3) })
	t.Run("village", func(t *testing.T) { checkResidentRuriFrom(t, 140, 1007, 2698, activities.Point{115, 1011}, 27) })
}
func checkResidentRuriFrom(t *testing.T, x, y, item int, at activities.Point, limit int) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 200, x, y)
		e.char.Level, e.char.HP = 70, -1
		e.setEventDone(4)
		if item == 2698 {
			npc := w.learnedExchangeNPC(activities.Route{Floor: 200, Action: "exchange", NPC: "jaruga/event/ruri03", Mobile: true})
			if npc == nil || !declaredMobileNPCPosition(npc, assistRoutePoint{200, at[0], at[1]}) {
				t.Error("undeclared diary position")
				return
			}
			w.exMoveNpc(npc, 200, at[0], at[1])
			e.setEventNow(39)
			w.addItem(e.inv, w.newItem(game.Items[2699]))
		}
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for i := 0; i < limit; i++ {
			now = now.Add(3 * time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "ruri-cave")
			if w.exBagEntries(e, item) == 1 {
				t.Logf("received %d in %d decisions", item, i+1)
				return
			}
			if !p.resident.nextPetQuest.IsZero() && now.Before(p.resident.nextPetQuest) {
				break
			}
		}
		t.Errorf("missing %d at floor %d (%d,%d), %s", item, e.floor, e.x, e.y, p.goal)
	})
}

func TestPlayerRuriRouteFromIsland(t *testing.T) {
	checkPlayerAssistQuestBattles(t, []nativeAssistQuestCase{
		{id: "ruri-cave", floor: 200, x: 307, y: 887, event: 39, reward: 2701,
			used: []int{2698, 2699}, guardFloors: []int{21009, 21014}},
	})
}

func TestPlayerRuriRouteFromVillage(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "ruri-mobile-player", 200, 140, 1007)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		w.Rules.EncounterRate = 0
		e.char.Level = 70
		e.setEventDone(4)
		e.setEventNow(39)
		w.addItem(e.inv, w.newItem(game.Items[2699]))
		plan, ok := playerAssistPlan("quest:ruri-cave")
		if !ok {
			t.Error("missing Ruri plan")
			return
		}
		step, ok := w.nativeActivityStep(e, plan)
		if !ok || !step.Target.Mobile || step.Blocked != "" {
			t.Error("expected mobile contact")
			return
		}
		npc := w.learnedExchangeNPC(step.Target)
		if npc == nil {
			t.Error("missing diary NPC")
			return
		}
		w.exMoveNpc(npc, 200, 115, 1011)
		task := &playerAssistTask{plan: plan}
		e.assistTask = task
		e.stepTokens = 2
		w.stepPlayerNativeActivity(e, task, step)
		if task.goal.x != 115 || task.goal.y != 1011 || e.x >= 140 {
			t.Errorf("walked away from nearby contact: goal=%+v x=%d", task.goal, e.x)
		}
	})
}
