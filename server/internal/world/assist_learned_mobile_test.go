package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentLearnsMovingRuriDiaryNPC(t *testing.T) {
	t.Run("nearby", func(t *testing.T) { checkMovingRuriDiary(t, false) })
	t.Run("island", func(t *testing.T) { checkMovingRuriDiary(t, true) })
}

func checkMovingRuriDiary(t *testing.T, island bool) {
	w, db, game := setup(t)
	start := assistRoutePoint{200, 143, 1006}
	var learned learnedAssistRoute
	var npc *entity
	var warpSection string
	prepare := func(e *entity) {
		e.char.Level, e.char.HP = 70, -1
		e.setEventDone(4)
		e.setEventNow(39)
		w.addItem(e.inv, w.newItem(game.Items[2699]))
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		npc = w.learnedExchangeNPC(activities.Route{Floor: 200, Action: "exchange", NPC: "jaruga/event/ruri03", Mobile: true})
		if npc == nil {
			t.Error("original moving diary NPC is missing")
			return
		}
		old := assistRoutePoint{npc.floor, npc.x, npc.y}
		for _, section := range strings.Split(npc.npc.Arg, "EventEnd") {
			if _, ok := data.ArgField(section, "NpcWarp"); ok {
				warpSection = section
				break
			}
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, start.Floor, start.X, start.Y)
		prepare(e)
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 240 {
			if w.exBagEntries(e, 2698) != 0 {
				break
			}
			now = now.Add(3 * time.Second)
			e.stepTokens = 2
			profile.nextStep, profile.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "ruri-cave")
		}
		for _, route := range w.learnedJourneys {
			if route.MobileContact != nil && route.Activity.Plan == "ruri-cave" {
				learned = route
				break
			}
		}
		if learned.ID == "" || *learned.MobileContact != old || learned.Trace[0].From != start || w.exBagEntries(e, 2698) != 1 {
			t.Errorf("resident did not learn the actual diary handover at %d (%d,%d)", e.floor, e.x, e.y)
		}
		if old == (assistRoutePoint{npc.floor, npc.x, npc.y}) {
			t.Error("the native diary exchange did not move the NPC")
		}
		w.removeAIActor(profile)
	})
	if t.Failed() {
		return
	}
	t.Logf("resident recorded %d observed moves before the original diary NPC changed location", len(learned.Trace))
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("the moving NPC route was not saved")
	}
	w.Do(func() {
		w.learnedJourneys = nil
		w.LoadAssistJourneys(1)
		if route := w.learnedJourneys[learned.ID]; route.MobileContact == nil || *route.MobileContact != *learned.MobileContact {
			t.Error("moving NPC approach did not survive reload at a different native location")
		}
	})

	playerStart := start
	if island {
		playerStart = assistRoutePoint{200, 308, 886}
	}
	c := newChar(t, db, "learned-moving-ruri-diary", playerStart.Floor, playerStart.X, playerStart.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil {
			t.Error("ineligible player could start the mobile route")
		}
		prepare(e)
	})
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == learned.ID && entry.Native && entry.Reason == ""
	}) {
		t.Fatal("the moving NPC route was missing from the eligible catalogue")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	var moved assistRoutePoint
	w.Do(func() {
		e := w.players[id]
		tick, restore := assistReplayClock(w, e)
		defer restore()
		for range 5 {
			e.stepTokens = 2
			tick()
		}
		if island && (e.assistTask == nil || e.assistTask.state != "running" || (e.x == playerStart.X && e.y == playerStart.Y)) {
			t.Error("distant player did not start walking toward the moved NPC")
		}
		previous := assistRoutePoint{npc.floor, npc.x, npc.y}
		w.exWarpNpc(npc, warpSection)
		moved = assistRoutePoint{npc.floor, npc.x, npc.y}
		if moved == previous || moved == *learned.MobileContact || e.fight != nil || w.exBagEntries(e, 2698) != 0 {
			t.Error("native NPC did not move again before the player reached it")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		tick, restore := assistReplayClock(w, e)
		defer restore()
		for range assistTraceLimit + 50 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			e.stepTokens = 2
			tick()
		}
		if e.assistTask != nil || w.exBagEntries(e, 2698) != 1 || w.exBagEntries(e, 2699) != 1 ||
			e.eventDone(39) || max(abs(e.x-moved.X), abs(e.y-moved.Y)) != 1 {
			detail := ""
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("player did not reach the latest NPC location and receive one diary: (%d,%d), target %+v, %s",
				e.x, e.y, moved, detail)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	w.Do(func() {
		if e := w.players[id]; e.assistTask != nil || w.exBagEntries(e, 2698) != 1 {
			t.Error("the diary route could be replayed after native progression")
		}
	})
}
