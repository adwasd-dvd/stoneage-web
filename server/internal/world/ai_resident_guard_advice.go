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

	// Only this quest has a death hold of its own. The other guardian
	// quests share one deadline with trials, failure streaks and fares,
	// so advice does not touch them.
	residentGuardAdviceQuest = "genou-cave"

	residentGuardAdviceLife  = residentBBSFresh
	residentGuardAdviceEvery = time.Minute
	residentGuardHoldStep    = 10 * time.Minute
	residentGuardHoldRenew   = 5 * time.Minute
	residentGuardNoteLimit   = 16

	// Asking, answering and reading back each wait for a step of their own.
	residentGuardAskAhead = 4 * residentGuardAdviceEvery
)

// residentGuardAdvice is a peer's evidence the resident is acting on.
type residentGuardAdvice struct {
	Post            int
	Level, PetLevel int
	Won             int64 // when the witness won
	Until           time.Time

	// Witness is the fight behind the answer when it was adopted. It is never
	// filled in later from what the thread carries by then.
	Witness string `json:",omitempty"`
}

// from tells whether h still carries the exact fight that was adopted. The
// same levels won again, or won by somebody else in the same second, are other
// evidence. Without a readable mark on both sides nothing shows they are one.
func (a residentGuardAdvice) from(h *residentQuestHelp) bool {
	return guardWitnessKnown(a.Witness) && h.Witness == a.Witness &&
		h.Proof == questProofWin && h.WitnessAt == a.Won && h.WitnessLevel == a.Level && h.WitnessPet == a.PetLevel
}

// guardWitness marks one real fight: whose it was, against which guardian and
// when. The witness's own record gives the same mark again after a reload. It
// only tells two fights apart: it proves no win, and is never shown or put
// into text.
func guardWitness(e *entity, key string, note residentGuardNote) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "guard-win\x00%s\x00%s\x00%d", e.aiActor.key, key, note.WonAt.UnixNano()))
	return fmt.Sprintf("%x", sum[:16])
}

func guardWitnessKnown(mark string) bool {
	return len(mark) == 32 && strings.Trim(mark, "0123456789abcdef") == ""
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

	// Held remembers that this loss had a native hold. The fee table drops
	// expired entries whenever another fare is paid.
	Held bool `json:",omitempty"`
	// waiting: a party or a run of this quest kept the answer from being
	// applied. The first step after it must not wait for the next minute.
	waiting bool
}

func (n residentGuardNote) last() time.Time {
	if n.WonAt.After(n.LostAt) {
		return n.WonAt
	}
	return n.LostAt
}

func stageGuard(stage activities.Stage) string {
	if stage.Target.Action == "battle" {
		return stage.Target.NPC
	}
	return stage.Target.ApproachGuard
}

func isStageGuard(stage activities.Stage, n *entity) bool {
	file := stageGuard(stage)
	return file != "" && n != nil && n.npc != nil && slices.Contains(n.npc.Args, "file:"+file)
}

// residentGuardKey names a guardian of the advised quest together with the
// enemies it fields. It is opaque and carries nothing about a resident.
func (w *World) residentGuardKey(n *entity) string {
	plan, ok := playerAssistPlan(playerQuestPrefix + residentGuardAdviceQuest)
	if !ok || w.game.Battle == nil {
		return ""
	}
	i := slices.IndexFunc(plan.Stage, func(stage activities.Stage) bool { return isStageGuard(stage, n) })
	if i < 0 {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s", stageGuard(plan.Stage[i]), n.npc.Arg)
	for _, id := range enemyNo(n.npc.Arg, 64) {
		if enemy := w.game.Battle.Enemies[data.Atoi(id)]; enemy != nil {
			fmt.Fprintf(h, "\x00%s:%d:%d:%d", id, enemy.TempNo, enemy.LvMin, enemy.LvMax)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:8])
}

// guardAhead tells whether the guardian behind key stands in the world as it
// is now and e has not already passed its part of the quest. A record or post
// saved before the guardian's data changed names a key nobody has any more.
func (w *World) guardAhead(e *entity, plan activities.Plan, key string) bool {
	return w.guardStillAhead(e, plan, key) != nil
}

func (w *World) guardStillAhead(e *entity, plan activities.Plan, key string) *entity {
	for _, stage := range plan.Stage {
		if stageGuard(stage) == "" || stage.Require.NotActive != 0 && e.eventNow(stage.Require.NotActive) ||
			stage.Phase == "accept" && e.eventNow(plan.Event) {
			continue
		}
		for _, n := range w.floors[stage.Target.Floor] {
			if isStageGuard(stage, n) && w.residentGuardKey(n) == key {
				return n
			}
		}
	}
	return nil
}

// guardLossStands tells whether e's recorded loss still concerns it: same
// life, recent, quest unfinished, and that guardian still to be beaten.
func (w *World) guardLossStands(e *entity, key string, note residentGuardNote) bool {
	plan, ok := playerAssistPlan(playerQuestPrefix + residentGuardAdviceQuest)
	return ok && note.Quest == plan.ID && !note.LostAt.IsZero() && note.LostTrans == e.char.Trans &&
		w.now().Before(note.LostAt.Add(residentGuardAdviceLife)) && !w.nativeActivityComplete(e, plan) && w.guardAhead(e, plan, key)
}

// residentGuardQuest is the advised quest when the resident was running it.
func residentGuardQuest(e *entity) (activities.Plan, bool) {
	r := e.aiActor.resident
	id := residentSelectedBid(r.intent).Quest
	if r.script != nil && r.script.activityID != "" {
		id = r.script.activityID
	}
	if id != residentGuardAdviceQuest {
		return activities.Plan{}, false
	}
	return playerAssistPlan(playerQuestPrefix + id)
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
		// One fight settles one adoption, whatever happens below.
		note.Advice = nil
		r.guardNotes[key] = note
		if note.LostTrans == e.char.Trans && now.Before(a.Until) && e.char.Level >= a.Level && petLevel >= a.PetLevel {
			w.settleGuardAdvice(e, key, *a, result == "win")
		}
	}
	if result == "win" {
		note.WonAt, note.WonLevel, note.WonPet, note.WonTrans = now, e.char.Level, petLevel, e.char.Trans
		note.LostAt, note.LostTrans, note.Quest, note.Build, note.Held = time.Time{}, 0, "", nil, false
		r.saveGuardNote(key, note)
		w.answerGuardHelp(e, key, note)
		return
	}
	plan, ok := residentGuardQuest(e)
	if !ok || w.nativeActivityComplete(e, plan) {
		return
	}
	note.LostAt, note.LostTrans, note.Quest, note.Build, note.Held = now, e.char.Trans, plan.ID, ft.initialTrainingLoadout, false
	r.saveGuardNote(key, note)
	r.nextGuardAdvice = time.Time{}
	w.askGuardHelp(e, plan, npc, key, note.LostAt)
}

// askGuardHelp opens a question unless one is live. Everyone of one life
// facing this guardian shares it; another life's answer would not help them.
// The board's own rule still stops a resident from repeating its question.
//
// A thread that ends before this loss does is asked again shortly before, so
// peers can answer the next one in time. Until they do, readers still use the
// old answer, and only to its own end.
func (w *World) askGuardHelp(e *entity, plan activities.Plan, npc *entity, key string, lost time.Time) {
	serves := servesLife(e.char.Trans)
	enough := min(lost.Add(residentGuardAdviceLife).Unix(), w.now().Add(residentGuardAskAhead).Unix())
	if w.guardHelpPost(key, func(p *ResidentBBSPost) bool { return p.Event.Until >= enough && serves(p) }) != nil {
		return
	}
	// What failed on earlier threads did not become evidence by their
	// expiry. The copy also outlives them on a busy board.
	help := &residentQuestHelp{Quest: plan.ID, Reason: questHelpDefeat, Item: npc.name, Guard: key, Life: e.char.Trans + 1, Refutals: w.guardRefutals(key)}
	w.postResidentBBSEvent(e, residentBBSBoardHelp, &ResidentBBSEvent{Kind: questHelpEvent, Target: plan.Title,
		Until: w.now().Add(residentGuardAdviceLife).Unix(), QuestHelp: help})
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

// guardThread tells whether post i is an intact question about this exact
// guardian, live or not. Malformed or conflicting posts are never evidence.
func (w *World) guardThread(i int, key string) bool {
	bbs, now := w.aiActors.bbs, w.now().Unix()
	p := bbs.posts[i]
	ev := p.Event
	return p.Board == residentBBSBoardHelp && p.Author != "" && ev != nil && ev.Kind == questHelpEvent && ev.QuestHelp != nil &&
		ev.QuestHelp.Reason == questHelpDefeat && ev.QuestHelp.Guard == key && bbs.uniquePostID(i) &&
		p.Created > 0 && p.Created <= now && ev.Until-p.Created <= int64(residentGuardAdviceLife/time.Second)
}

// guardHelpPost finds the newest live thread about this exact guardian.
func (w *World) guardHelpPost(key string, want func(*ResidentBBSPost) bool) *ResidentBBSPost {
	posts := w.aiActors.bbs.posts
	for i := len(posts) - 1; i >= 0; i-- {
		if w.guardThread(i, key) && w.now().Unix() < posts[i].Event.Until && want(posts[i]) {
			return posts[i]
		}
	}
	return nil
}

// servesLife matches the threads of one transmigration. A post from before
// Life serves the life that answered it; unanswered, it serves none, and the
// next resident that needs it asks again.
func servesLife(trans int) func(*ResidentBBSPost) bool {
	return func(p *ResidentBBSPost) bool {
		h := p.Event.QuestHelp
		if h.Life != 0 {
			return h.Life == trans+1
		}
		return h.Proof == questProofWin && h.WitnessTrans == trans
	}
}

// usableWin: an answer that does not say which fight it came from holds nobody.
// Its witness answers again from its own record.
func (h *residentQuestHelp) usableWin(now time.Time) bool {
	return h.Proof == questProofWin && guardWitnessKnown(h.Witness) && h.WitnessAt > 0 && h.WitnessAt <= now.Unix() && h.WitnessLevel > 0 && h.WitnessLevel <= MaxLevel &&
		h.WitnessPet >= 0 && h.WitnessPet <= MaxLevel && h.WitnessTrans >= 0 && !h.disputed()
}

func (h *residentQuestHelp) disputed() bool { return h.Failed > h.Worked }

// residentGuardRefutal is what readers of one transmigration found not to be
// enough. Lives do not share a record: a failure in one says nothing about
// another, and must not erase what the other already learned.
type residentGuardRefutal struct {
	Trans int   `json:"trans,omitempty"`
	At    int64 `json:"at"`
	Level int   `json:"level"`
	Pet   int   `json:"pet,omitempty"`
}

// covers tells whether every win that old refutes is refuted by r as well.
func (r residentGuardRefutal) covers(old residentGuardRefutal) bool {
	return r.Trans == old.Trans && r.At >= old.At && r.Level >= old.Level && r.Pet >= old.Pet
}

// addGuardRefutal keeps failures as they happened. One that another covers is
// dropped, which changes no answer. They are never merged: the latest time
// with the highest levels would be a failure nobody had.
func addGuardRefutal(list []residentGuardRefutal, r residentGuardRefutal) []residentGuardRefutal {
	if slices.ContainsFunc(list, func(old residentGuardRefutal) bool { return old.covers(r) }) {
		return list
	}
	return append(slices.DeleteFunc(list, r.covers), r)
}

// refute records that the current advice failed.
func (h *residentQuestHelp) refute(now time.Time) {
	h.Refutals = addGuardRefutal(h.Refutals, residentGuardRefutal{h.WitnessTrans, now.Unix(), h.WitnessLevel, h.WitnessPet})
}

// guardRefutals collects what failed against this guardian from every thread
// still on the board, so neither a newer thread nor a post from before
// Refutals existed hides another life's failure.
func (w *World) guardRefutals(key string) []residentGuardRefutal {
	var all []residentGuardRefutal
	add := func(r residentGuardRefutal) {
		if r.At > 0 && r.At <= w.now().Unix() {
			all = addGuardRefutal(all, r)
		}
	}
	for i, p := range w.aiActors.bbs.posts {
		if !w.guardThread(i, key) {
			continue
		}
		h := p.Event.QuestHelp
		for _, r := range h.Refutals {
			add(r)
		}
		add(residentGuardRefutal{h.RefutedTrans, h.RefutedAt, h.RefutedLevel, h.RefutedPet})
		// The oldest posts only counted the failure. It came after both the
		// win and the question.
		if h.Proof == questProofWin && h.disputed() {
			add(residentGuardRefutal{h.WitnessTrans, max(h.WitnessAt, p.Created), h.WitnessLevel, h.WitnessPet})
		}
	}
	return all
}

// guardWinRefuted tells whether note's win is a memory from before the failure
// that asks for no more than what failed in the same life. Only a later fight,
// or a win that asks for more, is new evidence.
func guardWinRefuted(failed []residentGuardRefutal, note residentGuardNote) bool {
	return slices.ContainsFunc(failed, func(r residentGuardRefutal) bool {
		more := note.WonLevel >= r.Level && note.WonPet >= r.Pet && (note.WonLevel > r.Level || note.WonPet > r.Pet)
		return note.WonTrans == r.Trans && note.WonAt.Unix() <= r.At && !more
	})
}

// guardWinRecord is what readers have already reported about this exact win. A
// win repeated on a newer thread keeps it, or one more failure would refute it
// there while the older thread still offers it. The threads hold copies of one
// record, so the fullest counts are taken and never added up. An expired
// thread still tells what happened, but offers nothing itself.
func (w *World) guardWinRecord(key, witness string, note residentGuardNote) (worked, failed int) {
	win := residentGuardAdvice{Level: note.WonLevel, PetLevel: note.WonPet, Won: note.WonAt.Unix(), Witness: witness}
	for i, p := range w.aiActors.bbs.posts {
		if !w.guardThread(i, key) {
			continue
		}
		if h := p.Event.QuestHelp; win.from(h) && h.WitnessTrans == note.WonTrans {
			worked, failed = max(worked, h.Worked), max(failed, h.Failed)
		}
	}
	return worked, failed
}

// answerGuardHelp reports e's own win on the live thread. One reply stays per
// thread: an easier win replaces it, and a disputed one gives way to any win
// the failure does not already refute.
func (w *World) answerGuardHelp(e *entity, key string, note residentGuardNote) {
	if note.WonAt.IsZero() || note.WonLevel <= 0 {
		return
	}
	p := w.guardHelpPost(key, servesLife(note.WonTrans))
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
	better := h.Proof != questProofWin || h.WitnessTrans != note.WonTrans || !guardWitnessKnown(h.Witness)
	if !better {
		better = h.disputed() || note.WonLevel <= h.WitnessLevel && note.WonPet <= h.WitnessPet &&
			(note.WonLevel < h.WitnessLevel || note.WonPet < h.WitnessPet)
	}
	if better && !guardWinRefuted(w.guardRefutals(key), note) {
		// Read before the win is written here, or this post would pass the
		// record of the win it replaces off as this one's.
		witness := guardWitness(e, key, note)
		worked, failed := w.guardWinRecord(key, witness, note)
		h.Proof, h.WitnessLevel, h.WitnessPet, h.WitnessTrans = questProofWin, note.WonLevel, note.WonPet, note.WonTrans
		h.Worked, h.Failed, h.Witness = worked, failed, witness
		h.WitnessAt, changed = note.WonAt.Unix(), true
		if !own {
			w.recordAIProfile(e.aiActor, "论坛回帖", fmt.Sprintf("按本人胜场答复%s的%s：单人获胜时人物 %d 级、战宠 %d 级",
				p.Event.Target, h.Item, note.WonLevel, note.WonPet))
		}
	}
	if changed {
		w.saveResidentBBSPost(p)
	}
}

// settleGuardAdvice returns the result of a fight at the adopted levels. Only
// the evidence that was adopted is counted: a thread that has moved on to
// another win is neither backed nor refuted by a fight at the old levels. Two
// threads can carry the same win while one takes over from the other. Both
// take the result, or the failed win would go on holding readers on one.
func (w *World) settleGuardAdvice(e *entity, key string, a residentGuardAdvice, won bool) {
	result := "再次战败，建议未奏效"
	if won {
		result = "获胜，建议有效"
	}
	carries := func(p *ResidentBBSPost) bool {
		return a.from(p.Event.QuestHelp) && p.Event.QuestHelp.WitnessTrans == e.char.Trans
	}
	adopted := w.guardHelpPost(key, func(p *ResidentBBSPost) bool { return p.ID == a.Post && carries(p) }) != nil
	if !adopted {
		result += "；原帖已换成别的胜场或失效，不计入"
	}
	w.recordAIProfile(e.aiActor, "论坛采信", fmt.Sprintf("按同伴建议练到人物 %d 级、战宠 %d 级后重试，%s", a.Level, a.PetLevel, result))
	if !adopted {
		return
	}
	for i, p := range w.aiActors.bbs.posts {
		if !w.guardThread(i, key) || w.now().Unix() >= p.Event.Until || !carries(p) {
			continue
		}
		h := p.Event.QuestHelp
		if won {
			h.Worked++
		} else {
			h.Failed++
			if h.disputed() {
				h.refute(w.now())
			}
		}
		w.saveResidentBBSPost(p)
	}
}

// stepResidentGuardAdvice answers other residents from memory and applies an
// answer to the resident's own loss. It runs before anything is chosen.
func (w *World) stepResidentGuardAdvice(e *entity) {
	if !w.guardAdviceActor(e) {
		return
	}
	r, now := e.aiActor.resident, w.now()
	if len(r.guardNotes) == 0 {
		return
	}
	// Seen before the limit: a party shorter than a minute may start and end
	// between two reads.
	if guardAdviceBusy(e) {
		r.guardAdviceWaits()
	}
	if now.Before(r.nextGuardAdvice) && !guardAdviceReleased(e) {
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

// guardAdviceBusy: the answer is a solo win, so team attempts and a live run
// of this quest are left alone. Any other script is not affected by a hold on
// this quest, and must not outlast it.
func guardAdviceBusy(e *entity) bool {
	s := e.aiActor.resident.script
	return e.party != nil || s != nil && s.activityID == residentGuardAdviceQuest
}

// guardAdviceWaits marks every loss whose answer cannot be applied now.
func (r *aiResident) guardAdviceWaits() {
	for key, note := range r.guardNotes {
		if !note.waiting && !note.LostAt.IsZero() {
			note.waiting = true
			r.guardNotes[key] = note
		}
	}
}

func guardAdviceReleased(e *entity) bool {
	if guardAdviceBusy(e) {
		return false
	}
	for _, note := range e.aiActor.resident.guardNotes {
		if note.waiting && !note.LostAt.IsZero() {
			return true
		}
	}
	return false
}

func (w *World) applyGuardAdvice(e *entity, key string, note residentGuardNote) {
	r := e.aiActor.resident
	if !w.guardLossStands(e, key, note) {
		// Another life, an old loss, a finished quest, or a guardian that is
		// passed or no longer exists: forget the loss, keep any win for others.
		note.LostAt, note.LostTrans, note.Quest, note.Build, note.Advice = time.Time{}, 0, "", nil, nil
		note.Held, note.waiting = false, false
		if note.WonAt.IsZero() {
			delete(r.guardNotes, key)
		} else {
			r.guardNotes[key] = note
		}
		return
	}
	_, held := r.nativeRouteFees[genouDeathHoldKey]
	note.Held, note.waiting = note.Held || held, guardAdviceBusy(e)
	r.guardNotes[key] = note
	// The thread this resident found may have expired since its loss. An old
	// answer is not carried over: peers are asked for their own records again.
	if note.Build == nil || !w.residentTrainingLoadout(e).saferForPaidRetry(*note.Build) {
		if plan, ok := playerAssistPlan(playerQuestPrefix + note.Quest); ok {
			if npc := w.guardStillAhead(e, plan, key); npc != nil {
				w.askGuardHelp(e, plan, npc, key, note.LostAt)
			}
		}
	}
	if note.waiting {
		return
	}
	p := w.guardHelpPost(key, func(p *ResidentBBSPost) bool {
		h := p.Event.QuestHelp
		return h.usableWin(w.now()) && h.WitnessTrans == e.char.Trans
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
	advice := residentGuardAdvice{Post: p.ID, Level: h.WitnessLevel, PetLevel: h.WitnessPet, Won: h.WitnessAt, Until: until, Witness: h.Witness}
	if !w.guardAdviceUnmet(e, note, advice) {
		return // keep an earlier adoption so the coming fight can report back
	}
	if !w.holdGuardRetry(e, note.Held, until) {
		return
	}
	if old := note.Advice; old == nil || old.Post != advice.Post || !old.from(h) {
		var gaps []string
		if e.char.Level < advice.Level {
			gaps = append(gaps, fmt.Sprintf("人物 %d→%d 级", e.char.Level, advice.Level))
		}
		if own := guardAdvicePetLevel(e); own < advice.PetLevel {
			gaps = append(gaps, fmt.Sprintf("战宠 %d→%d 级", own, advice.PetLevel))
		}
		w.recordAIProfile(e.aiActor, "论坛采信", fmt.Sprintf("%s：同伴单人胜过%s，本人还差%s，先练级，暂不重试",
			p.Event.Target, h.Item, strings.Join(gaps, "、")))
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
// It reports false when the loss never had such a hold. One that has run out
// may already be gone from the fee table.
func (w *World) holdGuardRetry(e *entity, held bool, limit time.Time) bool {
	r, now := e.aiActor.resident, w.now()
	if !held {
		return false
	}
	until := r.nativeRouteFees[genouDeathHoldKey]
	if r.nativeRouteFees == nil {
		r.nativeRouteFees = make(map[string]time.Time)
	}
	next := now.Add(residentGuardHoldStep)
	if limit.Before(next) {
		next = limit
	}
	if until.Sub(now) < residentGuardHoldRenew && next.After(until) {
		r.nativeRouteFees[genouDeathHoldKey] = next
	}
	r.scriptCheckpoint.guard(now, r.nativeRouteFees[genouDeathHoldKey])
	return true
}

// residentGuardAdvice is the read-only view for other decision code: the
// advice e has adopted for quest and does not meet yet. It checks the thread
// as it is now, so advice refuted or replaced since e last read it is gone at
// once. With several guardians the latest loss speaks, then the smaller key.
func (w *World) residentGuardAdvice(e *entity, quest string) (residentGuardAdvice, bool) {
	var found residentGuardAdvice
	if !w.guardAdviceActor(e) || quest != residentGuardAdviceQuest || e.party != nil {
		return found, false
	}
	var lost time.Time
	at := ""
	for key, note := range e.aiActor.resident.guardNotes {
		a := note.Advice
		if a == nil || !w.now().Before(a.Until) || !w.guardLossStands(e, key, note) || !w.guardAdviceUnmet(e, note, *a) ||
			at != "" && (note.LostAt.Before(lost) || note.LostAt.Equal(lost) && key > at) {
			continue
		}
		if w.guardHelpPost(key, func(p *ResidentBBSPost) bool {
			h := p.Event.QuestHelp
			return p.ID == a.Post && a.from(h) && h.usableWin(w.now()) && h.WitnessTrans == e.char.Trans
		}) != nil {
			found, lost, at = *a, note.LostAt, key
		}
	}
	return found, at != ""
}
