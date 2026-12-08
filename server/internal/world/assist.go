package world

import (
	"time"

	"sa/server/internal/proto"
)

type fieldAssist struct {
	regularEncounters bool
	hunt              string
	nextEncounter     time.Time
	healHP, petHP, mp int
	medicine, spirits bool
}

func (a *fieldAssist) stopStationary() {
	if a.hunt == "stationary" {
		a.hunt = ""
		a.nextEncounter = time.Time{}
	}
}

func (w *World) ConfigureAssist(charID int, config proto.AssistConfig) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		a := &e.assist
		a.regularEncounters = config.RegularEncounters
		a.healHP = max(0, min(95, config.HealHP))
		a.petHP = max(0, min(95, config.PetHP))
		a.mp = max(0, min(95, config.KeepMP))
		a.medicine, a.spirits = config.Medicine, config.Spirits
		if config.Hunt == a.hunt {
			return
		}
		if config.Hunt == "stationary" {
			var reason string
			switch {
			case w.game.Battle == nil || w.Rules.EncounterRate <= 0:
				reason = "此线路未开启野怪遇敌"
			case e.party != nil && e.party.slots[0] != e:
				reason = "组队时只有队长可以原地遇敌"
			default:
				if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area == nil || area.ProbMax <= 0 {
					reason = "这里没有野怪，请先到遇敌区域"
				}
			}
			if reason != "" {
				a.hunt = ""
				e.client.Send(&proto.AssistHuntState{Reason: reason})
				return
			}
		}
		switch config.Hunt {
		case "stationary", "patrol":
			a.hunt = config.Hunt
			a.nextEncounter = w.now().Add(10 * time.Second)
		default:
			a.hunt = ""
		}
	})
}

func (w *World) assistReducesWild(e *entity) bool {
	if e.party != nil && e.party.slots[0] != nil {
		e = e.party.slots[0]
	}
	if e.kind != "player" || e.assist.regularEncounters || e.stay || e.assist.hunt != "" || noEnemyFloor(e.floor) {
		return false
	}
	if a := e.aiActor; a != nil && a.resident != nil {
		r := a.resident
		return a.goal != "train" && (r.script == nil || !r.script.walk && !r.script.fast && !r.script.catch)
	}
	return true
}

func (w *World) assistStationary(e *entity, next *time.Time) {
	now := w.now()
	if next.IsZero() {
		*next = now.Add(10 * time.Second)
		return
	}
	if now.Before(*next) || e.busy() || e.window != nil || e.party != nil && e.party.slots[0] != e ||
		w.game.Battle == nil || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
		return
	}
	*next = now.Add(10 * time.Second)
	if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.ProbMax > 0 && w.randEnemyPass(e) {
		w.startBattle(e, area)
	}
}

func (w *World) tickAssistRecovery(e *entity) bool {
	a := &e.assist
	if (!a.medicine && !a.spirits) || e.busy() || e.window != nil {
		return false
	}
	maxHP, maxMP := w.maxHPMP(e)
	if e.char.HP > 0 && e.char.HP*100 < a.healHP*maxHP &&
		w.assistHealTarget(e, nil, 0, maxHP-e.char.HP) {
		return true
	}
	for _, slot := range []int{e.pets.Battle, e.pets.Ride} {
		p := w.petAt(e, slot)
		if p == nil || p.Away || p.HP <= 0 {
			continue
		}
		maxHP := w.petMaxHP(p)
		if p.HP*100 < a.petHP*maxHP && w.assistHealTarget(e, p, slot+1, maxHP-p.HP) {
			return true
		}
	}
	if a.medicine && e.char.MP*100 < a.mp*maxMP {
		if slot := w.residentRecoverySlotFor(e, false, false, maxMP-e.char.MP); slot >= 0 {
			w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
			return true
		}
	}
	return false
}

func (w *World) assistHealTarget(e *entity, pet *Pet, target, missing int) bool {
	if e.assist.spirits {
		reserve := 0
		if e.assist.mp > 0 {
			_, maxMP := w.maxHPMP(e)
			reserve = e.assist.mp * maxMP / 100
		}
		if slot, _, _ := w.healingSpirit(e, missing, e.char.MP-reserve, false, pet != nil, false); slot >= 0 {
			w.magicUseField(e, slot, target)
			return true
		}
	}
	if e.assist.medicine {
		if slot := w.residentRecoverySlotFor(e, true, false, missing); slot >= 0 {
			w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), pet)
			return true
		}
	}
	return false
}

func (w *World) assistPetVitals(e *entity, slot int) *proto.AssistPetVitals {
	if p := w.petAt(e, slot); p != nil && !p.Away {
		return &proto.AssistPetVitals{Name: p.displayName(), Level: p.Level, HP: p.HP, MaxHp: w.petMaxHP(p)}
	}
	return nil
}
