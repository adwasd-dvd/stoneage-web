package world

import (
	"strconv"
	"strings"

	"sa/server/internal/activities"
)

const questHelpEvent = "quest_help_v1"

// The public facts contain no diagnostic/model text or instructions to execute.
// Only the originating process can match a live action to this exact request.
// A reloaded thread remains readable but cannot acquire a new receipt.
type residentQuestHelp struct {
	Quest        string `json:"quest"`
	Reason       string `json:"reason"`
	Need         int    `json:"need"`
	Item         string `json:"item,omitempty"`
	WitnessLevel int    `json:"witnessLevel,omitempty"`
	Proof        string `json:"proof,omitempty"`
	Resolved     bool   `json:"resolved,omitempty"`

	// A lost guardian fight ("defeat") is matched by the guardian alone, so
	// it can still be answered after a reload. Worked and Failed count
	// readers that fought again on this exact win. Refutals keeps the levels
	// that failed, so an older win cannot bring them back (#713). Life is
	// the transmigration that asks, plus one, and only that life answers.
	// Posts from before it have none; see servesLife. Witness marks the one
	// fight an answer rests on; see guardWitness. It stays in the save.
	Guard        string `json:"guard,omitempty"`
	Life         int    `json:"life,omitempty"`
	WitnessPet   int    `json:"witnessPet,omitempty"`
	WitnessTrans int    `json:"witnessTrans,omitempty"`
	WitnessAt    int64  `json:"witnessAt,omitempty"`
	Worked       int    `json:"worked,omitempty"`
	Failed       int    `json:"failed,omitempty"`
	Witness      string `json:"witness,omitempty"`

	Refutals []residentGuardRefutal `json:"refutals,omitempty"`
	// The single record written before Refutals. Read, never written.
	RefutedAt    int64 `json:"refutedAt,omitempty"`
	RefutedLevel int   `json:"refutedLevel,omitempty"`
	RefutedPet   int   `json:"refutedPet,omitempty"`
	RefutedTrans int   `json:"refutedTrans,omitempty"`

	owner               residentExperienceLife
	task, phase         string
	destination, itemID int
}

// A review is already throttled by the native activity planner. Publish only
// shortages that are still real. A hidden dialogue or a failed payment alone
// never authorizes an appeal for items or money.
func (w *World) askResidentQuestHelp(e *entity, step activities.Step) {
	if !w.residentBBSEnabled() || !isResident(e) || e.aiActor.owner != nil || step.Blocked == "" || step.Task == "" || step.ProtectedHandIn {
		return
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + step.PlanID)
	if !ok || w.nativeActivityComplete(e, plan) {
		return
	}
	h := &residentQuestHelp{Quest: plan.ID, task: step.Task, phase: step.Phase, owner: residentExperienceLifeOf(e)}
	switch {
	case step.BagNeed > w.freeBagSlots(e):
		h.Reason, h.Need = "bag", step.BagNeed
	case step.Lack != nil:
		missing := *step.Lack
		h.Need = missing.Need()
		if missing.ID > 0 {
			def := w.game.Items[missing.ID]
			if def == nil || def.Name == "" || w.countItem(e, missing.ID) >= h.Need {
				return
			}
			h.Reason, h.Item, h.itemID = "item", def.Name, missing.ID
		} else {
			dest, err := strconv.Atoi(strings.TrimPrefix(missing.Name, "feather:"))
			if err != nil || dest <= 0 || !strings.HasPrefix(missing.Name, "feather:") || residentHasFreight(e) || w.residentQuestFeatherCount(e, missing.Name) >= h.Need {
				return
			}
			h.Reason, h.Item, h.destination = "feather", w.assistFloorName(dest), dest
		}
	default:
		for _, s := range plan.Stage {
			if s.Title == step.Task && s.Phase == step.Phase {
				h.Need = max(plan.PetSlots, s.FreePets)
				break
			}
		}
		if h.Need <= e.pets.freeCount() {
			return
		}
		h.Reason = "pet"
	}
	now := w.now()
	for _, p := range w.aiActors.bbs.posts {
		if p.Board != residentBBSBoardHelp || p.Author != e.aiActor.key || p.Event == nil || p.Event.Kind != questHelpEvent || now.Unix() >= p.Event.Until {
			continue
		}
		if q := p.Event.QuestHelp; q != nil && !q.Resolved && q.Quest == h.Quest && q.Reason == h.Reason && q.Item == h.Item {
			return
		}
	}
	w.postResidentBBSEvent(e, residentBBSBoardHelp, &ResidentBBSEvent{Kind: questHelpEvent, Target: plan.Title, Until: now.Add(residentBBSFresh).Unix(), QuestHelp: h})
}

// An independent resident may answer from the same native objective only.
// Report one verified flight or one successful interaction per thread.
// The author completing the original activity is a separate observation.
func (w *World) watchResidentQuestHelp(e *entity, plan activities.Plan, step activities.Step) func() {
	if !w.residentBBSEnabled() || !isResident(e) || e.aiActor.owner != nil || plan.ID != step.PlanID || step.Blocked != "" {
		return nil
	}
	switch step.Target.Action {
	case "feather", "gate", "exchange", "buy":
	default:
		return nil
	}
	bbs := w.aiActors.bbs
	if bbs.nextSeq[residentBBSBoardHelp] == 0 || w.nativeActivityComplete(e, plan) {
		return nil
	}
	now := w.now().Unix()
	life := residentExperienceLifeOf(e)
	var own []*ResidentBBSPost
	var reply *ResidentBBSPost
	var proof string
	for i, p := range bbs.posts {
		ev := p.Event
		if p.Board != residentBBSBoardHelp || ev == nil || ev.Kind != questHelpEvent || ev.QuestHelp == nil || ev.QuestHelp.Quest != plan.ID || ev.QuestHelp.Resolved ||
			p.Created > now || now >= ev.Until || !bbs.uniquePostID(i) {
			continue
		}
		h := ev.QuestHelp
		if p.Author == e.aiActor.key {
			if h.owner == life && h.task != "" {
				own = append(own, p)
			}
			continue
		}
		if reply != nil || h.task == "" || h.task != step.Task || h.phase != step.Phase || h.Proof != "" || h.owner.character == life.character {
			continue
		}
		switch h.Reason {
		case "feather":
			if step.Target.Action != "feather" || step.Target.To != h.destination || e.floor == h.destination {
				continue
			}
			proof = "flight"
		case "pet", "bag", "item":
			if step.Target.Action != "exchange" && step.Target.Action != "gate" ||
				h.Reason == "pet" && e.pets.freeCount() < h.Need ||
				h.Reason == "bag" && w.freeBagSlots(e) < h.Need ||
				h.Reason == "item" && w.countItem(e, h.itemID) < h.Need {
				continue
			}
			proof = "pass"
		default:
			continue
		}
		reply = p
	}
	if reply == nil && len(own) == 0 {
		return nil
	}
	event := step.DialogueEvent
	if event == 0 {
		event = plan.Event
	}
	started, done := event > 0 && e.eventNow(event), event > 0 && e.eventDone(event)
	return func() {
		if residentExperienceLifeOf(e) != life || e.aiActor.owner != nil {
			return
		}
		current := func(p *ResidentBBSPost) bool {
			return w.residentBBSPost(p.ID) == p && !p.Event.QuestHelp.Resolved && w.now().Unix() < p.Event.Until
		}
		completed := w.nativeActivityComplete(e, plan)
		if completed {
			for _, p := range own {
				if current(p) {
					p.Event.QuestHelp.Resolved = true
					w.saveResidentBBSPost(p)
				}
			}
		}
		if reply == nil || !current(reply) || reply.Event.QuestHelp.Proof != "" {
			return
		}
		advanced := event > 0 && !step.CleanEvent && !done && (e.eventDone(event) || !started && e.eventNow(event))
		if proof == "flight" && e.floor != step.Target.To || proof == "pass" && !completed && !advanced {
			return
		}
		h := reply.Event.QuestHelp
		h.WitnessLevel, h.Proof = e.char.Level, proof
		w.saveResidentBBSPost(reply)
	}
}
