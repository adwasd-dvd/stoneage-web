package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestImportedSpaceConfirmation(t *testing.T) {
	w, client, id, p, now := gapPlayer(t, "space-test")
	w.Do(func() {
		e := w.players[id]
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = &Item{ID: 1}
		}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{}
		}
		p.Contract.Requires.FreeBag = 2
		p.Contract.Requires.FreePetSlots = 1
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
	})
	row := gapEntry(t, w, client, id, p.ID)
	if !row.StartAnyway || len(row.Gaps) != 2 || row.Gaps[0].Fatal || row.Gaps[1].Fatal {
		t.Fatalf("unexpected gaps: %+v", row.Gaps)
	}
	cmd := proto.AssistTaskControl{ID: p.ID, Action: "start"}
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		if w.players[id].assistTask != nil {
			t.Error("unconfirmed start")
		}
	})
	cmd.StartAnyway = true
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("confirmed route blocked")
			return
		}
		d := w.importedAssistRoutes[p.ID]
		if d.script.MinFreeBag != 2 || e.assistTask.training.destination.script.MinFreeBag != 0 {
			t.Error("override must be private")
		}
		for range 30 {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			if e.assistTask == nil {
				break
			}
		}
		if e.assistTask != nil || e.x != d.anchor.x || e.y != d.anchor.y || e.pets.freeCount() != 0 || w.freeBagSlots(e) != 0 {
			t.Error("did not walk to endpoint with full inventory")
		}
		for _, a := range []string{activities.RouteBuy, activities.RouteCollect, activities.RouteUseFeather} {
			r := *d.script
			r.Steps = []activities.NativeRouteStep{{Action: a}}
			d.script = &r
			if code, _ := w.script2StartBlock(e, d, true); code == "" {
				t.Errorf("unsafe override %v", a)
			}
		}
	})
}

func TestImportedSpaceArrival(t *testing.T) {
	p := &activities.Script{ID: "s2-0a4f0100af8b", Category: "抓宠", Contract: &activities.ScriptContract{}}
	if got := playerScriptRequirements(&entity{}, p); got.FreePetSlots != 1 || got.FreeBag != 0 {
		t.Errorf("capture %+v", got)
	}
	if got := playerScriptRequirements(&entity{aiActor: &aiActorProfile{}}, p); got.FreePetSlots != 0 {
		t.Error("resident requirements changed")
	}
	p.ID, p.Category = "s2-016f789ce54f", "素材"
	if got := playerScriptRequirements(&entity{}, p); got.FreeBag != 1 || got.FreePetSlots != 0 {
		t.Errorf("material %+v", got)
	}
	p.Contract.Requires.FreeBag = 3
	if got := playerScriptRequirements(&entity{}, p); got.FreeBag != 3 {
		t.Error("explicit space requirement lost")
	}
}

func TestImportedSpaceLegacy(t *testing.T) {
	p := &activities.Script{ID: "s2-legacy", Contract: &activities.ScriptContract{}, Code: [][]string{{"waitmap", "2000", "3"}, {"set", "捉宠名称", "石龟|绿龟"}, {"buy", "饲料", "5"}}}
	if got := playerScriptRequirements(&entity{}, p); got.FreePetSlots != 1 || got.FreeBag != 1 {
		t.Errorf("old program: %+v", got)
	}
	if got := p.Requirements(); got.FreePetSlots != 0 || got.FreeBag != 0 {
		t.Error("shared contract changed")
	}
	p.Code[0] = []string{"waitmap", "2000", "3", "跳过"}
	if got := playerScriptRequirements(&entity{}, p); got.FreePetSlots != 0 || got.FreeBag != 0 {
		t.Error("optional steps required")
	}
}

func TestImportedSpaceGoldCapture(t *testing.T) {
	p := &activities.Script{ID: "assa-e52e9359865f"}
	target := &Pet{Name: "斑尼迪克"}
	e := &entity{pets: &petBag{Pool: []*Pet{target}}}
	if playerScriptRequirements(e, p).FreePetSlots != 1 {
		t.Fatal("a stored pet cannot satisfy the carried-pet branch")
	}
	e.pets.Pool = nil
	e.pets.Pets[0] = target
	if playerScriptRequirements(e, p).FreePetSlots != 0 {
		t.Fatal("the script exits without capturing when the target is already carried")
	}
}

func TestResidentGoldCaptureSlotReserve(t *testing.T) {
	run := &residentScriptRun{entryID: goldCaptureScriptID, catchNames: "斑尼迪克", catchLevel: 1}
	r := &aiResident{script: run}
	if residentDirectedCaptureMinimumSlots(r) != 2 {
		t.Fatal("travel must keep the opportunistic capture reserve")
	}
	run.catch = true
	if residentCaptureMinimumSlots(r) != 2 {
		t.Fatal("a concurrent commission must not take the last slot")
	}
	if residentDirectedCaptureMinimumSlots(r) != 1 {
		t.Fatal("the directed catch should use the last free slot")
	}
	run.entryID = "another-script"
	if residentDirectedCaptureMinimumSlots(r) != 2 {
		t.Fatal("a matching species alone must not relax the reserve")
	}
}
