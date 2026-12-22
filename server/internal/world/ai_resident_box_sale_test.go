package world

import (
	"testing"
	"time"
)

func TestResidentPetBufferBoxTrade(t *testing.T) {
	for _, variant := range []string{"sell", "changed", "late", "better", "owner", "learned", "goal", "takeover", "cash", "no-pool", "named"} {
		t.Run(variant, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				r.training.gateLayover = true
				r.disposition.Style = "经商"
				e.char.Gold = 8
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets = petBufferRoster(w, e)
				main := e.pets.Pets[0]
				main.Level = 125
				main.Vital, main.Str, main.Tgh, main.Dex = 21500, 19200, 17200, 16800
				main.HP = w.petMaxHP(main)
				for i, id := range map[int]int{1: 2260, 4: 2261} {
					q := w.petFromEnemy(g.Battle.Enemies[id])
					q.Level = 6
					gain := 50 * i
					q.Vital += gain
					q.Str += gain
					q.Tgh += gain
					q.Dex += gain
					q.HP = w.petMaxHP(q)
					e.pets.Pets[i] = q
				}
				original := e.pets.Pets
				weak := original[1]
				switch variant {
				case "owner":
					weak.Owner = e.char.ID
				case "learned":
					weak.Skills[0]++
				case "goal":
					r.intent.Ranking = &[13]residentBid{{trainee: weak}}
				case "better":
					weak.Vital += 8000
				case "cash":
					e.char.Gold = 3000
				case "no-pool":
					e.pets.Pool = make([]*Pet, poolLimit(e))
				case "named":
					weak.FreeName = "留用"
				}
				q := w.quoteResidentBoxSale(e)
				switch variant {
				case "sell", "changed", "late", "takeover":
				default:
					if q != nil && q.slot == 1 {
						t.Error("protected pet quoted")
					}
					return
				}
				if q == nil || q.slot != 1 || !w.stepResidentPetBuffer(e) {
					t.Errorf("missing sale quote eligible=%t/%t box=%t/%t", w.residentPetBufferSpare(e, 1), w.residentPetBufferSpare(e, 4), w.ordinaryBoxProspect(weak), w.ordinaryBoxProspect(original[4]))
					return
				}
				switch variant {
				case "changed":
					weak.FreeName = "留用"
				case "late":
					*now = now.Add(5 * time.Minute)
				case "takeover":
					e.assistTask = &playerAssistTask{}
				}
				for n := 0; n < 200 && r.petBuffer != nil; n++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepResidentPetBuffer(e)
				}
				if variant != "sell" {
					if e.pets.Pets != original || len(e.pets.Pool) != 0 || e.char.Gold != 8 {
						t.Error("trade after interruption")
					}
					return
				}
				if e.pets.freeCount() != 2 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != original[4] || e.char.Gold != 8+q.price-petPoolCost(e) || e.floor != fishingVillage || e.pets.Pets[0] != main || e.pets.Pets[2] != original[2] || e.pets.Pets[3] != original[3] {
					t.Errorf("settlement free=%d gold=%d pool=%d floor=%d", e.pets.freeCount(), e.char.Gold, len(e.pets.Pool), e.floor)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
