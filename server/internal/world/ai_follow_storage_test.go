package world

import (
	"encoding/json"
	"testing"
	"time"
)

func TestResidentFollowStorage(t *testing.T) {
	for _, mode := range []string{"walk", "money", "pool", "protected", "foreign", "changed", "expired", "free", "script", "commission"} {
		t.Run(mode, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				a := e.aiActor
				r := a.resident
				w.aiActors.adaptiveTraining = true
				e.char.Gold = 100000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				escort := w.petAt(e, e.pets.Battle)
				p := w.petFromEnemy(g.Battle.Enemies[1479])
				p.Owner, p.Level, p.FreeName = e.char.ID, 10, "原跟宠"
				slot := w.addPet(e, p)
				if slot < 0 || !w.dropPetFollow(e, slot) {
					t.Error("drop")
					return
				}
				for i, q := range e.pets.Pets {
					if q != nil {
						continue
					}
					q = w.petFromEnemy(g.Battle.Enemies[95])
					q.Owner, q.Level, q.HP = e.char.ID, 1, 20
					q.TempNo, q.Rare, q.LimitLevel = 95, 0, 0
					e.pets.Pets[i] = q
				}
				e.pets.Standby = 14
				spare := e.pets.Pets[4]
				fee := petPoolCost(e)
				switch mode {
				case "money":
					e.char.Gold = fee - 1
				case "pool":
					e.pets.Pool = make([]*Pet, poolLimit(e))
				case "protected":
					spare.AutoSwap = true
				case "foreign":
					e.follow.ground.owner++
				case "script":
					r.script = &residentScriptRun{}
				case "commission":
					spare.CommissionID = 1
				}
				switch mode {
				case "money", "pool", "protected", "foreign", "script", "commission":
					if w.stepFollowStorage(e) || r.followStorage != nil || e.pets.Pets[4] != spare || e.follow == nil {
						t.Error("unsafe", mode)
					}
					return
				}
				if w.residentSalePetSlot(e) >= 0 {
					t.Error("sale while following")
				}
				start := e.floor
				w.stepAIResident(e)
				if r.followStorage == nil || r.followStorage.spare != spare {
					t.Errorf("no start slot=%d goal=%s", w.residentRewardStorageSlot(e), a.goal)
					return
				}
				switch mode {
				case "changed":
					copy := *spare
					e.pets.Pets[4] = &copy
				case "expired":
					*now = now.Add(3 * time.Minute)
				case "free":
					e.pets.Pets[4] = nil
				}
				if mode == "changed" || mode == "expired" {
					if w.stepFollowStorage(e) || len(e.pets.Pool) != 0 || e.char.Gold != 100000 {
						t.Error("stale")
					}
					return
				}
				for tick := 0; tick < 180 && e.follow != nil; tick++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					if e.char.Gold != 100000 && len(e.pets.Pool) == 0 {
						t.Errorf("unexpected spending tick=%d gold=%d goal=%s", tick, e.char.Gold, a.goal)
						return
					}
				}
				if e.follow != nil || e.pets.Following != nil || e.pets.Pets[4] != p || w.petAt(e, e.pets.Battle) != escort {
					if e.follow != nil {
						t.Log("position", e.x, e.y, e.follow.x, e.follow.y, "trip", r.followStorage != nil)
					}
					t.Errorf("failed reclaim floor=%d goal=%s pool=%d free=%d", e.floor, a.goal, len(e.pets.Pool), e.pets.freeCount())
					return
				}
				if mode == "free" {
					if len(e.pets.Pool) != 0 || e.char.Gold != 100000 {
						t.Error("unnecessary deposit")
					}
					return
				}
				if e.floor == start || e.floor != r.circuit.petShopFloor || len(e.pets.Pool) != 1 || e.pets.Pool[0] != spare || e.char.Gold != 100000-fee || w.stepFollowStorage(e) {
					t.Error("wrong deposit", e.floor, e.char.Gold)
					return
				}
				done := make(chan struct{})
				w.saves <- func() { close(done) }
				<-done
				raw, err := w.db.GetKV(t.Context(), a.key)
				var state aiActorSave
				if err != nil || json.Unmarshal([]byte(raw), &state) != nil || state.Gold != 100000-fee {
					t.Error("save")
					return
				}
				b := w.loginPets(state.Pets)
				if b.Following != nil || b.Pets[4] == nil || b.Pets[4].FreeName != p.FreeName || len(b.Pool) != 1 || b.Pool[0].TempNo != spare.TempNo {
					t.Error("reload")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
