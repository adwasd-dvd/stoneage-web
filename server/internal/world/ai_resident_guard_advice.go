package world

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// A resident that loses a solo guardian fight asks on the help board. Another
// resident answers only from its own native solo win against that same
// guardian, with the levels it won at. The reader compares those levels with
// its own and trains first when it is short, instead of paying for the same
// losing trip again. The next fight at the advised levels goes back on the
// thread, so advice that did not work stops holding anyone (#713, #1941).
//
// Advice only prolongs a death hold the resident already has. It never
// shortens one, starts a quest, buys a ticket or skips a requirement.
const (
	questHelpDefeat = "defeat"
	questProofWin   = "win"

	residentGuardAdviceLife  = residentBBSFresh
	residentGuardAdviceEvery = time.Minute
	residentGuardHoldStep    = 10 * time.Minute
	residentGuardHoldRenew   = 5 * time.Minute
	residentGuardNoteLimit   = 16
)

// residentGuardAdvice is a peer's evidence the resident is acting on.
type residentGuardAdvice struct {
	Post            int
	Level, PetLevel int
	Until           time.Time
}

// residentGuardNote is one resident's own record against one guardian,
// keyed by residentGuardKey. A changed guardian gets a new key, so old
// results never apply to it.
type residentGuardNote struct {
	WonAt                      time.Time `json:",omitzero"`
	WonLevel, WonPet, WonTrans int       `json:",omitempty"`
	LostAt                     time.Time `json:",omitzero"`
	LostTrans                  int       `json:",omitempty"`
	Quest                      string    `json:",omitempty"`
	Build                      *residentTrainingLoadout
	Advice                     *residentGuardAdvice `json:",omitempty"`
}

func (n residentGuardNote) last() time.Time {
	if n.WonAt.After(n.LostAt) {
		return n.WonAt
	}
	return n.LostAt
}

func planUsesGuard(plan activities.Plan, args []string) string {
	for _, stage := range plan.Stage {
		for _, file := range []string{stage.Target.ApproachGuard, stage.Target.NPC} {
			if file == "" || file == stage.Target.NPC && stage.Target.Action != "battle" {
				continue
			}
			if slices.Contains(args, "file:"+file) {
				return file
			}
		}
	}
	return ""
}

// residentGuardKey names a guardian of a native activity together with the
// enemies it fields. It is opaque and carries nothing about a resident.
func (w *World) residentGuardKey(n *entity) string {
	if n == nil || n.npc == nil || w.game.Battle == nil {
		return ""
	}
	file := ""
	for _, plan := range residentActivities {
		if file = planUsesGuard(plan, n.npc.Args); file != "" {
			break
		}
	}
	if file == "" {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s", file, n.npc.Arg)
	for _, id := range enemyNo(n.npc.Arg, 64) {
		if enemy := w.game.Battle.Enemies[data.Atoi(id)]; enemy != nil {
			fmt.Fprintf(h, "\x00%s:%d:%d:%d", id, enemy.TempNo, enemy.LvMin, enemy.LvMax)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:8])
}

// residentGuardQuest is the activity the resident was running at the guard.
func residentGuardQuest(e *entity, n *entity) (activities.Plan, bool) {
	r := e.aiActor.resident
	id := residentSelectedBid(r.intent).Quest
	if r.script != nil && r.script.activityID != "" {
		id = r.script.activityID
	}
	for _, plan := range residentActivities {
		if plan.ID == id && planUsesGuard(plan, n.npc.Args) != "" {
			return plan, true
		}
	}
	return activities.Plan{}, false
}

func (w *World) guardAdviceActor(e *entity) bool {
	return w.residentBBSEnabled() && isResident(e) && e.aiActor.owner == nil
}

// noteResidentGuardFight runs before experience is settled, so the levels are
// the ones the fight was fought at. Only a clear solo result is evidence.
func (w *World) noteResidentGuardFight(e *entity, ft *fight, result string) {
	npc := ft.room.npc
	if npc == nil || !w.guardAdviceActor(e) || result != "win" && result != "lose" {
		return
	}
	players := 0
	for _, f := range ft.b.F {
		if f != nil && f.Player {
			players++
		}
	}
	me := ft.b.F[ft.slot]
	if players != 1 || me == nil || result == "win" && (me.HP <= 0 || me.Flown) {
		return
	}
	key := w.residentGuardKey(npc)
	if key == "" {
		return
	}
	r, now := e.aiActor.resident, w.now()
	petLevel := 0
	if pet := ft.b.F[ft.slot+5]; pet != nil {
		petLevel = pet.Level
	}
	note := r.guardNotes[key]
	if a := note.Advice; a != nil {
		if note.LostTrans == e.char.Trans && now.Before(a.Until) && e.char.Level >= a.Level && petLevel >= a.PetLevel {
			w.settleGuardAdvice(e, key, *a, result == "win")
		}
		note.Advice = nil
	}
	if result == "win" {
		note.WonAt, note.WonLevel, note.WonPet, note.WonTrans = now, e.char.Level, petLevel, e.char.Trans
		note.LostAt, note.LostTrans, note.Quest, note.Build = time.Time{}, 0, "", nil
		r.saveGuardNote(key, note)
		w.answerGuardHelp(e, key, note)
		return
	}
	plan, ok := residentGuardQuest(e, npc)
	if !ok || w.nativeActivityComplete(e, plan) {
		return
	}
	note.LostAt, note.LostTrans, note.Quest, note.Build = now, e.char.Trans, plan.ID, ft.initialTrainingLoadout
	r.saveGuardNote(key, note)
	r.nextGuardAdvice = time.Time{}
	// Everyone facing this guardian shares one open thread.
	if w.guardHelpPost(key, func(*ResidentBBSPost) bool { return true }) == nil {
		w.postResidentBBSEvent(e, residentBBSBoardHelp, &ResidentBBSEvent{Kind: questHelpEvent, Target: plan.Title,
			Until:     now.Add(residentGuardAdviceLife).Unix(),
			QuestHelp: &residentQuestHelp{Quest: plan.ID, Reason: questHelpDefeat, Item: npc.name, Guard: key}})
	}
}

func (r *aiResident) saveGuardNote(key string, note residentGuardNote) {
	if r.guardNotes == nil {
		r.guardNotes = make(map[string]residentGuardNote)
	}
	if _, known := r.guardNotes[key]; !known && len(r.guardNotes) >= residentGuardNoteLimit {
		oldest := ""
		for k, n := range r.guardNotes {
			if oldest == "" || n.last().Before(r.guardNotes[oldest].last()) || n.last().Equal(r.guardNotes[oldest].last()) && k < oldest {
				oldest = k
			}
		}
		delete(r.guardNotes, oldest)
	}
	r.guardNotes[key] = note
}

// guardHelpPost finds the newest live thread about this exact guardian.
// Malformed, expired, future or conflicting posts are never evidence.
func (w *World) guardHelpPost(key string, want func(*ResidentBBSPost) bool) *ResidentBBSPost {
	bbs, now := w.aiActors.bbs, w.now().Unix()
	for i := len(bbs.posts) - 1; i >= 0; i-- {
		p := bbs.posts[i]
		ev := p.Event
		if p.Board != residentBBSBoardHelp || p.Author == "" || ev == nil || ev.Kind != questHelpEvent || ev.QuestHelp == nil ||
			ev.QuestHelp.Reason != questHelpDefeat || ev.QuestHelp.Guard != key || !bbs.uniquePostID(i) ||
			p.Created <= 0 || p.Created > now || now >= ev.Until || ev.Until-p.Created > int64(residentGuardAdviceLife/time.Second) {
			continue
		}
		if want(p) {
			return p
		}
	}
	return nil
}

func (h *residentQuestHelp) usableWin() bool {
	return h.Proof == questProofWin && h.WitnessLevel > 0 && h.WitnessLevel <= MaxLevel &&
		h.WitnessPet >= 0 && h.WitnessPet <= MaxLevel && h.WitnessTrans >= 0 && !h.disputed()
}

func (h *residentQuestHelp) disputed() bool { return h.Failed > h.Worked }

// answerGuardHelp reports e's own win on the live thread. One reply stays per
// thread: an easier win replaces it, and a disputed one gives way only to a
// win that asks for more than the advice that failed.
func (w *World) answerGuardHelp(e *entity, key string, note residentGuardNote) {
	if note.WonAt.IsZero() || note.WonLevel <= 0 {
		return
	}
	p := w.guardHelpPost(key, func(*ResidentBBSPost) bool { return true })
	if p == nil {
		return
	}
	h := p.Event.QuestHelp
	own := p.Author == e.aiActor.key
	if own && note.WonAt.Unix() < p.Created {
		return // an earlier win does not answer the author's later loss
	}
	changed := own && !h.Resolved
	h.Resolved = h.Resolved || own
	better := h.Proof != questProofWin
	if !better && h.WitnessTrans == note.WonTrans {
		if h.disputed() {
			better = note.WonLevel >= h.WitnessLevel && note.WonPet >= h.WitnessPet && (note.WonLevel > h.WitnessLevel || note.WonPet > h.WitnessPet)
		} else {
			better = note.WonLevel <= h.WitnessLevel && note.WonPet <= h.WitnessPet && (note.WonLevel < h.WitnessLevel || note.WonPet < h.WitnessPet)
		}
	}
	if better {
		h.Proof, h.WitnessLevel, h.WitnessPet, h.WitnessTrans = questProofWin, note.WonLevel, note.WonPet, note.WonTrans
		h.Worked, h.Failed, changed = 0, 0, true
		if !own {
			w.recordAIProfile(e.aiActor, "论坛回帖", fmt.Sprintf("按本人胜场答复%s的%s：单人获胜时人物 %d 级、战宠 %d 级",
				p.Event.Target, h.Item, note.WonLevel, note.WonPet))
		}
	}
	if changed {
		w.saveResidentBBSPost(p)
	}
}

func (w *World) settleGuardAdvice(e *entity, key string, a residentGuardAdvice, won bool) {
	result := "再次战败，建议未奏效"
	if won {
		result = "获胜，建议有效"
	}
	w.recordAIProfile(e.aiActor, "论坛采信", fmt.Sprintf("按同伴建议练到人物 %d 级、战宠 %d 级后重试，%s", a.Level, a.PetLevel, result))
	p := w.guardHelpPost(key, func(p *ResidentBBSPost) bool { return p.ID == a.Post })
	if p == nil {
		return
	}
	h := p.Event.QuestHelp
	if h.Proof != questProofWin || h.WitnessLevel > a.Level || h.WitnessPet > a.PetLevel || h.WitnessTrans != e.char.Trans {
		return // the thread now carries other evidence than the one tried
	}
	if won {
		h.Worked++
	} else {
		h.Failed++
	}
	w.saveResidentBBSPost(p)
}

// stepResidentGuardAdvice answers other residents from memory and applies an
// answer to the resident's own loss. It runs before anything is chosen.
func (w *World) stepResidentGuardAdvice(e *entity) {
	if !w.guardAdviceActor(e) {
		return
	}
	r, now := e.aiActor.resident, w.now()
	if len(r.guardNotes) == 0 || now.Before(r.nextGuardAdvice) {
		return
	}
	r.nextGuardAdvice = now.Add(residentGuardAdviceEvery)
	keys := make([]string, 0, len(r.guardNotes))
	for key := range r.guardNotes {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		note := r.guardNotes[key]
		w.answerGuardHelp(e, key, note)
		if !note.LostAt.IsZero() {
			w.applyGuardAdvice(e, key, note)
		}
	}
}

func (w *World) applyGuardAdvice(e *entity, key string, note residentGuardNote) {
	r, now := e.aiActor.resident, w.now()
	plan, ok := playerAssistPlan(playerQuestPrefix + note.Quest)
	if !ok || note.LostTrans != e.char.Trans || !now.Before(note.LostAt.Add(residentGuardAdviceLife)) || w.nativeActivityComplete(e, plan) {
		// Another life, an old loss or a finished quest: forget the loss,
		// keep any win for others.
		note.LostAt, note.LostTrans, note.Quest, note.Build, note.Advice = time.Time{}, 0, "", nil, nil
		if note.WonAt.IsZero() {
			delete(r.guardNotes, key)
		} else {
			r.guardNotes[key] = note
		}
		return
	}
	if e.party != nil || r.script != nil {
		return // the answer is a solo win; leave team attempts and live runs alone
	}
	p := w.guardHelpPost(key, func(p *ResidentBBSPost) bool {
		h := p.Event.QuestHelp
		return h.usableWin() && h.WitnessTrans == e.char.Trans
	})
	if p == nil {
		note.Advice = nil
		r.guardNotes[key] = note
		return
	}
	h := p.Event.QuestHelp
	until := time.Unix(p.Event.Until, 0)
	if end := note.LostAt.Add(residentGuardAdviceLife); end.Before(until) {
		until = end
	}
	advice := residentGuardAdvice{Post: p.ID, Level: h.WitnessLevel, PetLevel: h.WitnessPet, Until: until}
	if !w.guardAdviceUnmet(e, note, advice) {
		return // keep an earlier adoption so the coming fight can report back
	}
	if !w.holdGuardRetry(e, note.Quest, until) {
		return
	}
	if old := note.Advice; old == nil || old.Post != advice.Post || old.Level != advice.Level || old.PetLevel != advice.PetLevel {
		var gaps []string
		if e.char.Level < advice.Level {
			gaps = append(gaps, fmt.Sprintf("人物 %d→%d 级", e.char.Level, advice.Level))
		}
		if own := guardAdvicePetLevel(e); own < advice.PetLevel {
			gaps = append(gaps, fmt.Sprintf("战宠 %d→%d 级", own, advice.PetLevel))
		}
		w.recordAIProfile(e.aiActor, "论坛采信", fmt.Sprintf("%s：同伴单人胜过%s，本人还差%s，先练级，暂不重试",
			plan.Title, h.Item, strings.Join(gaps, "、")))
	}
	note.Advice = &advice
	r.guardNotes[key] = note
}

// The battle slot is empty for a while after a defeat. That is not a lower
// level: fall back to the best pet carried, so the gap stays a real one.
func guardAdvicePetLevel(e *entity) int {
	if e.pets == nil {
		return 0
	}
	if i := e.pets.Battle; i >= 0 && i < len(e.pets.Pets) && e.pets.Pets[i] != nil {
		return e.pets.Pets[i].Level
	}
	best := 0
	for _, pet := range e.pets.Pets {
		if pet != nil {
			best = max(best, pet.Level)
		}
	}
	return best
}

// A clearly stronger build than the one that lost may retry at any level.
func (w *World) guardAdviceUnmet(e *entity, note residentGuardNote, a residentGuardAdvice) bool {
	if e.char.Level >= a.Level && guardAdvicePetLevel(e) >= a.PetLevel {
		return false
	}
	return note.Build == nil || !w.residentTrainingLoadout(e).saferForPaidRetry(*note.Build)
}

// holdGuardRetry prolongs the resident's existing death hold in short steps.
// It reports false when there is no such hold to prolong.
func (w *World) holdGuardRetry(e *entity, quest string, limit time.Time) bool {
	r, now := e.aiActor.resident, w.now()
	next := now.Add(residentGuardHoldStep)
	if limit.Before(next) {
		next = limit
	}
	if quest == "genou-cave" {
		until, ok := r.nativeRouteFees[genouDeathHoldKey]
		if !ok {
			return false
		}
		if until.Sub(now) < residentGuardHoldRenew && next.After(until) {
			r.nativeRouteFees[genouDeathHoldKey] = next
		}
		return true
	}
	program := w.aiActors.activityScripts[quest]
	if program == nil {
		return false
	}
	outcome, ok := r.scriptExperience[program.ID]
	if !ok || outcome.Deaths == 0 || outcome.Useful {
		return false
	}
	if outcome.Until.Sub(now) < residentGuardHoldRenew && next.After(outcome.Until) {
		outcome.Until = next
		r.scriptExperience[program.ID] = outcome
	}
	return true
}

// residentGuardAdvice is the read-only view for other decision code: the
// advice e has adopted for quest and does not meet yet.
func (w *World) residentGuardAdvice(e *entity, quest string) (residentGuardAdvice, bool) {
	if !w.guardAdviceActor(e) {
		return residentGuardAdvice{}, false
	}
	for _, note := range e.aiActor.resident.guardNotes {
		if note.Quest == quest && note.Advice != nil && note.LostTrans == e.char.Trans &&
			w.now().Before(note.Advice.Until) && w.guardAdviceUnmet(e, note, *note.Advice) {
			return *note.Advice, true
		}
	}
	return residentGuardAdvice{}, false
}
