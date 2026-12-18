package world

import (
	"fmt"
	"time"

	"sa/server/internal/proto"
)

const campEvent = "mountPractice"

// A witnessed level-up, never an XP rate, shopping instruction or safety override.
type residentCampEvidence struct {
	Area    int                     `json:"area"`
	Species int                     `json:"species"`
	From    int                     `json:"from"`
	To      int                     `json:"to"`
	Build   residentTrainingLoadout `json:"build"`
}

type mountCampTrial struct {
	pet      *Pet
	stop     trainingTransportStop
	evidence residentCampEvidence
}

func (w *World) beginCampTrial(e *entity, pet *Pet, stop trainingTransportStop) {
	r := e.aiActor.resident
	r.campTrial = nil
	if !w.residentBBSEnabled() || pet == nil || r.practicePet != pet {
		return
	}
	r.campTrial = &mountCampTrial{pet, stop, residentCampEvidence{Area: stop.encounter, Species: pet.TempNo, From: pet.Level, Build: w.residentTrainingLoadout(e)}}
}

func (w *World) noteCampTrial(e *entity, ft *fight, results []proto.PetResult, won bool) {
	r := e.aiActor.resident
	t := r.campTrial
	r.campTrial = nil
	room := ft.room
	if !won || r.returning || r.intent.Goal != "pet" || r.practicePet != t.pet || w.petAt(e, ft.pet) != t.pet || ft.pet != e.pets.Battle || r.mountCampArea != t.stop.encounter ||
		e.floor != t.stop.floor || room.practiceArea == nil || room.practiceArea.Index != t.stop.encounter || room.practiceArea.Floor != e.floor || room.npc != nil || room.onEnd != nil || len(room.members) != 1 || room.members[0] != e {
		return
	}
	c := t.evidence
	for _, result := range results {
		if result.Slot != ft.pet || result.Exp <= 0 || result.Level != t.pet.Level || t.pet.TempNo != c.Species {
			continue
		}
		if result.LevelUp == 0 && result.Level == c.From {
			r.campTrial = t
			return
		}
		if result.LevelUp != 1 || result.Level != c.From+1 {
			return
		}
		c.To = result.Level
		w.postResidentBBSEvent(e, "chat", &ResidentBBSEvent{Kind: campEvent, Floor: e.floor, X: e.x, Y: e.y, Party: 1, Camp: &c, Target: fmt.Sprintf("%s从 Lv.%d 升至 Lv.%d，出发时可能已有经验", t.pet.Name, c.From, c.To)})
		return
	}
}

// Only rank a camp already selected by residentMountCamp. Never consume free text.
func (w *World) campReference(e *entity, slot int, stop trainingTransportStop) int {
	if e.floor != fishingVillage || !w.residentBBSEnabled() || w.residentBBSPartySize(e) != 1 {
		return 0
	}
	pet := w.petAt(e, slot)
	if pet == nil {
		return 0
	}
	now, b := w.now(), w.aiActors.bbs
	best := 0
	for _, p := range b.posts {
		ev := p.Event
		if p.Board != "chat" || p.Version != 1 || p.Line != w.aiActors.line || p.ID <= best || b.conflictedIDs[p.ID] || p.Author == "" || p.Author == e.aiActor.key || p.Training != nil || p.Experience != nil || ev == nil || ev.Kind != campEvent || ev.Camp == nil || ev.Party != 1 || ev.Floor != stop.floor || ev.Level <= 0 || ev.Level > e.char.Level {
			continue
		}
		c := ev.Camp
		age := now.Sub(time.Unix(p.Created, 0))
		if age < 0 || age >= residentBBSFresh || c.Area != stop.encounter || c.Species != pet.TempNo || c.From != pet.Level || c.To != c.From+1 {
			continue
		}
		a, z := w.residentTrainingLoadout(residentWithBattlePet(e, slot)), c.Build
		if z.Health > 0 && z.PetHealth > 0 && a.Attack >= z.Attack && a.Defense >= z.Defense && a.Speed >= z.Speed && a.Health >= z.Health && a.PetAttack >= z.PetAttack && a.PetDefense >= z.PetDefense && a.PetHealth >= z.PetHealth && a.Sustain >= z.Sustain {
			best = p.ID
		}
	}
	return best
}
