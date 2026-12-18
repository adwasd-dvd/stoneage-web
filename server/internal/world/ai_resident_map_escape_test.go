package world

import (
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentMapEscape(t *testing.T) {
	for _, kind := range []string{"return", "refused", "denied", "egg", "marlon", "practice", "swap", "doctor", "locked mount", "locked battle", "script", "cargo", "logout loss", "buff", "cooldown", "moved", "new target", "party", "wait"} {
		t.Run(kind, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				p := e.aiActor
				r := p.resident
				e.inv = &inventory{}
				e.inv[data.EquipSlots] = w.newItem(g.Items[1578])
				gold := e.char.Gold
				floor, x, y := e.floor, e.x, e.y
				if kind == "script" || kind == "denied" || kind == "refused" {
					program.Floor = e.floor
					program.Code = [][]string{{"log", "0"}, {"delay", "30000"}, {"end"}}
					w.startResidentScript(e, program)
					if kind == "refused" {
						run := r.script
						e.water = 1
						if !w.executeResidentScriptLine(e, run, "log", []string{"0"}) || r.escape.pending != nil || r.script != run || run.pc != 0 || run.acted || run.backtrack || run.retries != 1 {
							t.Error("refused request must retry in place")
						}
						e.water = 0
						*now = now.Add(3 * time.Second)
					}
					if kind == "denied" {
						run := r.script
						w.executeResidentScriptLine(e, run, "log", []string{"0"})
						if r.escape.pending == nil || run.pc != 0 || run.acted {
							t.Error("premature progress")
						}
						e.water = 1
						if w.finishResidentReentry(e) || r.script != run || run.pc != 0 || run.acted {
							t.Error("rejected login advanced")
						}
						return
					}
					p.nextStep = *now
					w.stepAIActors(*now, true, true, false)
					if p.entity == nil || p.entity == e || r.scriptCheckpoint == nil {
						t.Error("script did not relog")
						return
					}
					if !w.resumeResidentScript(p.entity) || r.script == nil || r.script.pc != 1 || !r.script.acted {
						t.Error("lost next step")
					}
					return
				}
				switch kind {
				case "egg", "marlon", "practice", "swap":
					switch kind {
					case "egg":
						e.pets.Pets[0] = &Pet{Egg: &PetEgg{Feeds: 1}}
					case "marlon":
						r.marlon = &marlonTrip{}
					case "practice":
						r.practicePet = &Pet{}
					case "swap":
						r.petSwap = &residentPetSwapHold{}
					}
					if w.requestResidentReentry(e) {
						t.Error("would invalidate pet state")
					}
					return
				case "doctor":
					r.doctorTraining = &doctorTraining{}
				case "locked mount", "locked battle":
					w.startResidentScript(e, program)
					r.script.mountChosen = kind == "locked mount"
					r.script.battleChosen = kind == "locked battle"
					if w.requestResidentReentry(e) {
						t.Error("would forget pet selection")
					}
					return
				case "party":
					e.party = &party{}
				case "buff":
					e.water = 20
				case "cargo", "logout loss":
					for _, d := range g.Items {
						if d != nil && (kind == "cargo" && d.Type == data.ItemWares || kind == "logout loss" && d.DropAtLogout) {
							e.inv[data.EquipSlots+1] = w.newItem(d)
							break
						}
					}
					if e.inv[data.EquipSlots+1] == nil {
						t.Error("missing fixture")
						return
					}
				}
				// Use the real path search against an impassable tile.
				f := g.Floors[floor]
				goal := aiWaypoint{}
				found := false
				for i := range f.Tiles {
					gx, gy := i%f.W, i/f.W
					if _, warp := g.WarpAt(floor, gx, gy); !warp && !g.Tiles.Walkable(f, gx, gy) {
						goal = aiWaypoint{x: gx, y: gy}
						found = true
						break
					}
				}
				if !found {
					t.Error("missing blocked tile")
					return
				}
				miss := func() {
					*now = now.Add(5 * time.Second)
					w.walkAIResident(p.entity, goal)
				}
				for range 3 {
					miss()
				}
				if r.escape.pending != nil {
					t.Error("early")
				}
				if kind == "wait" {
					*now = now.Add(time.Minute)
				}
				if kind == "new target" {
					w.walkAIResident(e, aiWaypoint{x: x, y: y})
					if r.blockedWalk != 0 || r.escape.pending != nil {
						t.Error("changed target retained failure count")
					}
					return
				}
				miss()
				switch kind {
				case "doctor", "party", "cargo", "logout loss", "wait":
					if r.escape.pending != nil || e.floor != floor || e.x != x || e.y != y {
						t.Error("unsafe escape")
					}
					e.party = nil
					return
				case "buff":
					if r.escape.pending != nil {
						t.Error("would lose buff")
					}
					return
				case "moved":
					e.x++
					if w.finishResidentReentry(e) {
						t.Error("changed location")
					}
					return
				}
				if !w.finishResidentReentry(e) || p.entity == nil || p.entity == e {
					t.Error("did not relog")
					return
				}
				fresh := p.entity
				if fresh.floor != floor || fresh.x != x || fresh.y != y || fresh.char.Gold != gold || w.countItem(fresh, 1578) != 1 || w.players[e.id] != fresh {
					t.Error("lost state")
				}
				if w.requestResidentReentry(fresh) {
					t.Error("login loop")
				}
				if kind == "cooldown" {
					return
				}
				home := w.elderPos(fresh)
				for range 4 {
					miss()
				}
				if fresh.floor != home.Floor || fresh.x != home.X || fresh.y != home.Y || r.escape.pending != nil {
					t.Errorf("did not return %d,%d floor %d", fresh.x, fresh.y, fresh.floor)
				}
			})
			if w.Panics() != 0 {
				t.Error("simulation panic")
			}
		})
	}
}
