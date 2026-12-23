package world

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"sa/server/internal/proto"
)

// A human's assist checkpoint (#659). When the player goes offline with a
// running or paused task, or in the middle of a panel route, the store keeps
// where it stopped under its own key. On the next login the panel asks
// "上次的脚本停在第 N 步，是否继续"; on confirmation the server task starts
// again with the approvals valid across sessions and resumes its step. A
// panel route continues at its saved line. The checkpoint, its checks and
// the interruption count are the ones residents use (script_checkpoint.go).

// assistTaskResume is what a human's task needs to start again where it
// stopped. Command retains eligible confirmations. Its gold limit is what
// was left of the confirmed budget.
type assistTaskResume struct {
	Command      proto.AssistTaskControl `json:"command"`
	TrainingStep int                     `json:"trainingStep"`    // -1 when the task has no route step
	Route        bool                    `json:"route,omitempty"` // a panel route: the panel continues it at Step
	// RouteHash fingerprints the route's steps as the panel ran them, so an
	// edited route with the same ID is not resumed at an old line (#659).
	RouteHash string `json:"routeHash,omitempty"`
	CaveFill  string `json:"caveFill,omitempty"` // interrupted campaign leg, never a purchase order
	// Planned routes have no catalog entry of their own. Recompile the original
	// order and match its steps before interpreting the saved cursor.
	Parts []string                `json:"parts,omitempty"`
	Pair  *trainingPairCheckpoint `json:"pair,omitempty"`
	// Resolve once at login. A later change of formation must never bind
	// another object, even an identical pet placed in the same slot.
	boundPair trainingPair
}

type trainingPairCheckpoint struct {
	Ride   int    `json:"ride"`
	Battle int    `json:"battle"`
	Digest string `json:"digest"`
}

// Pets have no persistent unique ID. Match the two occupied slots and
// their saved records in role order, independent of the active formation.
func (p trainingPair) checkpoint(b *petBag) *trainingPairCheckpoint {
	if b == nil || p.ride == nil || p.battle == nil || p.ride == p.battle {
		return nil
	}
	ride, battle := slices.Index(b.Pets[:], p.ride), slices.Index(b.Pets[:], p.battle)
	if ride < 0 || battle < 0 {
		return nil
	}
	raw, err := json.Marshal([2]*Pet{p.ride, p.battle})
	if err != nil {
		return nil
	}
	return &trainingPairCheckpoint{Ride: ride, Battle: battle, Digest: fmt.Sprintf("%x", sha256.Sum256(raw))}
}

func assistCheckpointKey(charID int) string { return fmt.Sprintf("assist-checkpoint:v1:%d", charID) }

// Continuing a task after login still requires fresh consent to use a
// feather. Apply this to older checkpoints as well as new saves.
func resetCaveTicketApproval(cmd *proto.AssistTaskControl) {
	switch cmd.ID {
	case playerQuestPrefix + "genou-cave", playerQuestPrefix + "ruri-cave",
		playerQuestPrefix + "shinku-cave", playerQuestPrefix + "hekisei-cave",
		caveCampaignID, playerQuestPrefix + "dark-cave-entry":
		cmd.ConfirmTicket = false
	}
}

// MM supply orders are recomputed from current inventory and route.
// A different order can have the same ID and price as the interrupted one.
func resetMMSupplyApproval(cmd *proto.AssistTaskControl) {
	if cmd.ID == mmKelStock || cmd.ID == mmFordSupply {
		cmd.ConfirmItems = nil
		cmd.ConfirmGold, cmd.GoldLimit, cmd.ConfirmTicket = false, 0, false
	}
}

// assistTaskCheckpoint records a human's running or paused task, or nil.
func (w *World) assistTaskCheckpoint(e *entity, task *playerAssistTask) *scriptCheckpoint {
	if task == nil || task.state != "running" && task.state != "paused" || task.mm != nil || task.mmParent != nil {
		return nil
	}
	if task.after != nil {
		// Only the parent is resumable. The saved inventory already includes
		// paid lines, and any remainder needs a fresh quote and approval.
		if cp := task.after.caveFill; cp != nil {
			cp.SavedAt = w.now()
			return cp
		}
		return nil
	}
	if task.start.ID == "" {
		return nil
	}
	id, title := task.identity()
	resume := &assistTaskResume{Command: task.start, TrainingStep: -1}
	resume.Command.Action, resume.Command.FillItems, resume.Command.FillGold = "start", nil, 0
	step, stepTitle := 1, ""
	switch {
	case id == marjuApproachID:
		// Restart from the current location, never with a prior shop authorization.
		resume.Command.ConfirmGold, resume.Command.GoldLimit = false, 0
	case id == dreamTripID:
		a, event := w.dreamTripEntry(e)
		if task.dream == nil || a.Reason != "" || event != task.dream.event || task.dream.hasLight != w.hasItem(e, 2603) {
			return nil
		}
		resume.RouteHash = w.dreamCheckpoint(e, event)
		// World.leave saves this checkpoint before removing temporary items.
		if task.dream.hasLight && w.game.Items[2603] != nil && w.game.Items[2603].DropAtLogout {
			resume.RouteHash = fmt.Sprintf("dream:%d/%t/0", event, e.eventNow(event))
		}
		stepTitle = a.Steps[0]
	case id == antelopeID:
		a := w.antelopeCatalog(e)
		if e.floor == 31706 || !w.antelopeMatches(e, task.gems) || a.Reason != "" || a.GoldBudget != task.goldRemaining || !slices.Equal(antelopeItems(task.gems.legs), a.MaterialIDs) {
			return nil
		}
		resume.RouteHash = w.antelopeHash(e)
		resume.Command.ConfirmItems = antelopeItems(task.gems.legs)
		stepTitle = a.Steps[0]
	case id == yamTripID:
		resume.Command.ConfirmGold, resume.Command.GoldLimit = false, 0
		a := w.yamTripEntry(e)
		if task.meng == nil || a.Reason != "" || a.GoldBudget != task.goldRemaining || task.meng.signature != w.yamTripHash(e) || !slices.Equal(task.meng.remainingItems(), a.MaterialIDs) {
			return nil
		}
		resume.RouteHash = task.meng.signature
		resume.Command.ConfirmItems = task.meng.remainingItems()
		stepTitle = a.Steps[0]
	case id == mengID:
		a := w.mengEntry(e)
		if task.meng == nil || a.Reason != "" || a.GoldBudget != task.goldRemaining || task.meng.signature != w.mengHash(e) || !slices.Equal(task.meng.remainingItems(), a.MaterialIDs) {
			return nil
		}
		resume.RouteHash = task.meng.signature
		resume.Command.ConfirmItems = task.meng.remainingItems()
		stepTitle = a.Steps[0]
	case id == mineID:
		a := w.mineEntry(e)
		if task.mine == nil || a.Reason != "" || a.GoldBudget != task.goldRemaining || task.mine.book != w.hasItem(e, 2477) || task.mine.ore > w.countItem(e, 2471) {
			return nil
		}
		resume.RouteHash = w.mineHash(e)
		stepTitle = a.Steps[0]
	case id == cedarID:
		a := w.cedarEntry(e)
		if a.Reason != "" || !slices.Equal(a.MaterialIDs, task.start.ConfirmItems) {
			return nil
		}
		resume.RouteHash = fmt.Sprintf("cedar:%d", w.countItem(e, 2468))
		stepTitle = a.Steps[0]
	case task.gems != nil && dragonChoice(id) != nil:
		// Never persist approval to fly. Request a fresh confirmation before departure.
		if dragonDeparture(e.floor) {
			return nil
		}
		a, trip := w.dragonEntry(e, dragonChoice(id))
		if trip == nil || a.Reason != "" || !slices.Equal(a.MaterialIDs, task.start.ConfirmItems) {
			return nil
		}
		stepTitle = trip.legs[0].title
		resume.RouteHash = id
	case task.gems != nil:
		// Save only the still authorized flights. Recalculate from native
		// inventory on reconnect instead of trusting an old walking cursor.
		a, trip := w.gemEntry(e)
		if a.Reason != "" || trip == nil || trip.scholar != task.gems.scholar || len(task.gems.legs) == 0 {
			return nil
		}
		var left []int
		for _, leg := range task.gems.legs {
			if leg.feather != 0 {
				left = append(left, leg.feather)
			}
		}
		if !slices.Equal(a.MaterialIDs, append(left, 2760, 2761, 2762, 2763, 2764)) {
			return nil
		}
		resume.Command.ConfirmItems = a.MaterialIDs
		stepTitle = task.gems.legs[0].title
		resume.RouteHash = fmt.Sprintf("gems:%d", trip.scholar)
	case id == compassPrizeID || id == dragonReturnID:
		return nil // Reconfirm spending after reconnect.
	case id == radishTradeID:
		stepTitle = "用白萝卜（19703）与柯奥产的红萝卜（12093）各一根换上等白萝卜"
	case id == radishID:
		stepTitle = task.detail
		if task.radishPicked {
			step, stepTitle = 3, radishReturnTitle
		} else if w.hasItem(e, gardenerShovel) {
			step = 2
		}
	case task.ore != nil:
		entry, r := w.oreEntry(e, task.start.ID)
		if r.fromKui || r != *task.ore || r.budget != task.goldRemaining || entry.Reason != "" {
			return nil
		}
		step, stepTitle = int(r.stage), task.detail
		resume.Command.ConfirmItems = entry.MaterialIDs
	case task.sadon != 0:
		a, p := w.sadonEntry(e)
		if a.Reason != "" || !task.sadonMatches(p, a.MaterialIDs, e.fight != nil) {
			return nil
		}
		step, stepTitle = int(p), sadonSteps[p]
		resume.Command.ConfirmItems = a.MaterialIDs
	case task.rex != 0:
		// Reconfirm an unspent ticket after login.
		if task.rex == rexFlight {
			return nil
		}
		a, p := w.rexEntry(e)
		if p == rexSwap && !sameIntSet(task.start.ConfirmItems, a.MaterialIDs) {
			return nil
		}
		if a.Reason != "" || (p != task.rex && !(task.rex == rexMining && p == rexSwap || task.rex == rexDuel && p == rexFinish)) {
			return nil
		}
		step, stepTitle = int(p), rexSteps[p]
		resume.Command.ConfirmItems = a.MaterialIDs
	case task.jan != nil:
		if task.jan.departureFloor != 0 {
			return nil
		}
		entry, phase := w.janEntry(e)
		if phase != task.jan.phase || entry.GoldBudget > task.goldRemaining || entry.Reason != "" || phase < janFinish && countIntValue(task.start.ConfirmItems, janTicket(e)) != 1 {
			return nil
		}
		step, stepTitle = int(phase), task.detail
		resume.Command.ConfirmItems = entry.MaterialIDs

	case task.mail != 0:
		entry, phase := w.goayaMailEntry(e)
		if phase != task.mail || entry.Reason != "" {
			return nil
		}
		step, stepTitle = int(phase), task.detail
		resume.Command.ConfirmItems = entry.MaterialIDs

	case task.haro != 0:
		entry, phase := w.haroEntry(e)
		if phase != task.haro || entry.GoldBudget > task.goldRemaining || phase != haroDeliver && !sameIntSet(task.start.ConfirmItems, entry.MaterialIDs) {
			return nil
		}
		step, stepTitle = int(phase), task.detail
		resume.Command.ConfirmItems = entry.MaterialIDs
	case task.jot != nil:
		// The player authorized the sequence of stones, not just the first ID.
		// Narrow the saved confirmation to the held stone and remaining flights.
		entry, run := w.jotEntry(e)
		if _, why := w.jotRunGap(e, task); why != "" {
			return nil
		}
		if run.withoutSpare != task.jot.withoutSpare || entry.ID != id || run.next != task.jot.next || !slices.Equal(run.flights, task.jot.flights) || entry.GoldBudget > task.goldRemaining {
			return nil
		}
		step, stepTitle = run.next+1, task.detail
		resume.RouteHash = run.checkpointKey()
		resume.Command.GoldLimit = min(resume.Command.GoldLimit, entry.GoldBudget)
		if entry.GoldBudget == 0 {
			resume.Command.ConfirmGold = false
		}
		resume.Command.ConfirmItems = entry.MaterialIDs
	case task.training != nil:
		if t := task.training; t.destination.petPair {
			resume.boundPair = t.pair
		}
		step, resume.TrainingStep = task.training.step+1, task.training.step
		// Recheck the gate landing after reconnect. The encounter itself is
		// opt-in and must never be restarted by a checkpoint.
		if (task.reason == sigWaiting || task.reason == sigHunting) && resume.TrainingStep > 0 {
			step--
			resume.TrainingStep--
		}
		if t := task.training; t.strictOrder && (len(t.chain) > 1 || routeNeedsPlayer(t.destination.script)) {
			if len(t.chain) > 1 {
				for _, segment := range t.chain {
					resume.Parts = append(resume.Parts, segment.id)
				}
			}
			resume.RouteHash = assistPlanRouteHash(t.destination)
		}
		if _, ok := villageCrossings[id]; ok || sotVerifiedWalk(id) {
			resume.RouteHash = assistPlanRouteHash(task.training.destination)
		}
		if resume.Command.ConfirmGold {
			resume.Command.GoldLimit = max(0, min(resume.Command.GoldLimit, task.training.budget))
		}
	case task.plan.ID != "":
		if current, ok := w.playerActivityStep(e, task.plan); ok {
			step, stepTitle = activityStepNumber(task.plan, current), current.Task
		}
	}
	resetCaveTicketApproval(&resume.Command)
	resetMMSupplyApproval(&resume.Command)
	if id == playerQuestPrefix+marjuPlan {
		resume.Command.ConfirmGold, resume.Command.GoldLimit = false, 0
	}
	if task.training == nil && resume.Command.ConfirmGold {
		resume.Command.GoldLimit = max(0, min(resume.Command.GoldLimit, task.goldRemaining))
	}
	cp := w.newScriptCheckpoint(e, id, title, step)
	cp.StepTitle = stepTitle
	cp.countInterruption(task.resumed)
	cp.Assist = resume
	return cp
}

// routeCheckpoint records a panel route at its current line (step is
// 1-based). The panel keeps the route text; the server keeps the place.
func (w *World) routeCheckpoint(e *entity, id string, step int, hash string) *scriptCheckpoint {
	title := "地图选点路线"
	for _, program := range w.assistPrograms {
		if program.ID == id && id != "" {
			title = program.Title
			break
		}
	}
	cp := w.newScriptCheckpoint(e, id, title, step)
	cp.Assist = &assistTaskResume{TrainingStep: -1, Route: true, RouteHash: hash}
	return cp
}

// keepAssistCheckpoint runs when a human goes offline. It stores the task
// or route in progress, keeps an offer the player has not answered yet, and
// clears a checkpoint that was offered at login and is now answered.
func (w *World) keepAssistCheckpoint(e *entity) {
	w.persistLogoutCheckpoint(e, w.captureLogoutCheckpoint(e))
}

// Capture the cursor and original pet objects before battle or party teardown
// can end the task. Do not snapshot a fighter's pre-settlement HP.
func (w *World) captureLogoutCheckpoint(e *entity) *scriptCheckpoint {
	cp := w.assistTaskCheckpoint(e, e.assistTask)
	if cp == nil && e.assistRoute != nil {
		cp = e.assistRoute
		cp.countInterruption(e.assistRouteResumed)
	}
	if cp == nil {
		cp = e.assistOffer
	}
	return cp
}

func (w *World) persistLogoutCheckpoint(e *entity, cp *scriptCheckpoint) {
	if cp != nil && cp.Assist != nil {
		// Match the original objects against the final roster, including an
		// unanswered offer. Never adopt a substitute from the active formation.
		pair := cp.Assist.boundPair.checkpoint(e.pets)
		if cp.Assist.CaveFill != "" && cp.Assist.Pair != nil && pair == nil {
			cp = nil // never downgrade a missing bound pair to an unrestricted offer
		} else {
			cp.Assist.Pair = pair
		}
	}
	if cp == nil && !e.assistCheckpointStored {
		// A replacement may have started, stopped and logged out before the
		// login callback. Check the stored ID on the save queue, after the read
		// and before the next login. Never overwrite an unrelated paid trip.
		if program := e.supersededLoginProgram; program != "" {
			key := assistCheckpointKey(e.id)
			w.saves <- func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				raw, err := w.db.GetKV(ctx, key)
				if err != nil {
					w.log.Warn("核对旧辅助断点失败", "error", err)
					return
				}
				var old scriptCheckpoint
				if raw != "" && json.Unmarshal([]byte(raw), &old) == nil && old.Program == program {
					if err := w.db.PutKV(ctx, key, ""); err != nil {
						w.log.Warn("清除旧辅助断点失败", "error", err)
					}
				}
			}
		}
		return
	}
	w.storeAssistCheckpoint(e.id, cp)
}

func (w *World) storeAssistCheckpoint(charID int, cp *scriptCheckpoint) {
	value := ""
	if cp != nil {
		raw, err := json.Marshal(cp)
		if err != nil {
			return
		}
		value = string(raw)
	}
	key := assistCheckpointKey(charID)
	w.enqueue(key, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := w.db.PutKV(ctx, key, value); err != nil {
			w.log.Warn("保存辅助脚本断点失败", "char", charID, "error", err)
		}
	})
}

// offerAssistCheckpoint reads the character's checkpoint after its earlier
// logout writes and offers it on the panel.
func (w *World) offerAssistCheckpoint(e *entity) {
	key := assistCheckpointKey(e.id)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		raw, err := w.db.GetKV(ctx, key)
		if err != nil || raw == "" {
			return
		}
		var cp scriptCheckpoint
		if json.Unmarshal([]byte(raw), &cp) != nil || cp.Assist == nil {
			return
		}
		w.post(func() { w.presentLoginCheckpoint(e, &cp) })
	}
}

// A login read may complete after an entire replacement run. Never offer
// the old cursor again, even if the new task already stopped.
func (w *World) presentLoginCheckpoint(e *entity, cp *scriptCheckpoint) {
	if w.players[e.id] != e {
		return
	}
	if e.supersededLoginProgram != "" && cp.Program == e.supersededLoginProgram {
		// Let logout persist the current task or clear the abandoned offer.
		e.assistCheckpointStored = true
		return
	}
	if a := cp.Assist; a.Pair != nil && e.pets != nil {
		pair := trainingPair{w.petAt(e, a.Pair.Ride), w.petAt(e, a.Pair.Battle)}
		if saved := pair.checkpoint(e.pets); saved != nil && *saved == *a.Pair {
			a.boundPair = pair
		}
	}
	w.presentAssistCheckpoint(e, cp)
}

func (w *World) presentAssistCheckpoint(e *entity, cp *scriptCheckpoint) {
	if w.players[e.id] != e {
		return
	}
	e.assistCheckpointStored = true
	if e.assistTask != nil || e.assistRoute != nil {
		return // already running something; the next logout replaces the checkpoint
	}
	stopped := func(detail string) {
		w.storeAssistCheckpoint(e.id, nil)
		e.assistCheckpointStored = false
		e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: detail})
	}
	switch {
	case cp.expired(w.now(), assistCheckpointMaxAge):
		stopped(fmt.Sprintf("上次的脚本「%s」停在第 %d 步，已超过一天，需要时请从头开始", cp.Title, cp.Step))
		return
	case cp.Assist.Route && (e.floor != cp.Floor || max(abs(e.x-cp.X), abs(e.y-cp.Y)) > 20):
		stopped(fmt.Sprintf("上次的脚本「%s」停在第 %d 步，但角色已不在原处，需要时请从头开始", cp.Title, cp.Step))
		return
	}
	resetCaveTicketApproval(&cp.Assist.Command)
	resetMMSupplyApproval(&cp.Assist.Command)
	if cp.Assist.Command.ID == yamTripID || cp.Assist.Command.ID == marjuApproachID || cp.Assist.Command.ID == playerQuestPrefix+marjuPlan {
		// An unanswered login offer may be saved again on logout.
		cp.Assist.Command.ConfirmGold, cp.Assist.Command.GoldLimit = false, 0
	}
	e.assistOffer = cp
	detail := cp.prompt()
	if cp.stalled() {
		detail += fmt.Sprintf("（已连续中断 %d 次没有进展）", cp.Interruptions)
	}
	if !cp.Assist.Route && cp.questChanged(e) {
		detail += "离线期间任务进度有变化，继续时按当前进度接着做。"
	}
	e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "checkpoint", Detail: detail,
		Step: cp.Step, Route: cp.Assist.Route, RouteHash: cp.Assist.RouteHash})
}

// resumeAssistCheckpoint answers the panel's "继续". A server task starts
// again with the saved confirmations and continues from the saved step; a
// panel route continues on the panel, so the server only clears its copy.
func (w *World) resumeAssistCheckpoint(e *entity) {
	cp := e.assistOffer
	if cp == nil || cp.Assist == nil {
		e.client.Send(&proto.AssistTaskStatus{State: "stopped", Detail: "没有可以继续的脚本断点"})
		return
	}
	if task := e.assistTask; task != nil {
		task.sendStatus(e, task.state, task.detail, true)
		return
	}
	clear := func() {
		e.assistOffer = nil
		w.storeAssistCheckpoint(e.id, nil)
		e.assistCheckpointStored = false
	}
	if cp.Assist.Route {
		clear()
		e.assistRouteResumed = cp
		return
	}
	if why := w.caveFillOfferBlock(e); why != "" {
		e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "checkpoint", Step: cp.Step, Detail: why})
		return
	}
	var task *playerAssistTask
	var outcome assistTaskResult
	if len(cp.Assist.Parts) > 0 {
		task, outcome = w.restartAssistPlan(e, cp)
	} else if cp.Program == dreamTripID || cp.Assist.Command.ID == dreamTripID {
		a, event := w.dreamTripEntry(e)
		if cp.Program != cp.Assist.Command.ID || cp.Step != 1 || a.Reason != "" || cp.Assist.RouteHash != w.dreamCheckpoint(e, event) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "请重新确认梦幻洞窟委托与先见之光"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == antelopeID || cp.Assist.Command.ID == antelopeID {
		if cp.Program != cp.Assist.Command.ID || cp.Step != 1 || e.floor == 31706 || cp.Assist.RouteHash != w.antelopeHash(e) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "请重新确认黄金羚羊委托与羽毛"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == yamTripID || cp.Assist.Command.ID == yamTripID {
		if cp.Program != cp.Assist.Command.ID || cp.Step != 1 || cp.Assist.RouteHash != w.yamTripHash(e) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "请重新确认送斧行程和单人票"})
			return
		}
		cp.Assist.Command.ConfirmGold, cp.Assist.Command.GoldLimit = false, 0
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == mengID || cp.Assist.Command.ID == mengID {
		if cp.Program != cp.Assist.Command.ID || cp.Step != 1 || cp.Assist.RouteHash != w.mengHash(e) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "请重新确认梦德委托与羽毛"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == mineID || cp.Assist.Command.ID == mineID {
		if cp.Program != cp.Assist.Command.ID || cp.Step != 1 || cp.Assist.RouteHash != w.mineHash(e) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "请重新确认采石权利书和矿石"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == cedarID || cp.Assist.Command.ID == cedarID {
		if cp.Program != cp.Assist.Command.ID || cp.Assist.RouteHash != fmt.Sprintf("cedar:%d", w.countItem(e, 2468)) || cp.Step != 1 || !slices.Equal(cp.Assist.Command.ConfirmItems, []int{2478, 2468}) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "请重新确认木材和许可证"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if dragonChoice(cp.Program) != nil || dragonChoice(cp.Assist.Command.ID) != nil {
		if cp.Program != cp.Assist.Command.ID || cp.Assist.RouteHash != cp.Program || cp.Step != 1 || !slices.Equal(cp.Assist.Command.ConfirmItems, dragonInputs) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "请重新确认龙洞奖励"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == gemsID || cp.Assist.Command.ID == gemsID {
		a, trip := w.gemEntry(e)
		if cp.Program != cp.Assist.Command.ID || trip == nil || cp.Assist.RouteHash != fmt.Sprintf("gems:%d", trip.scholar) || !slices.Equal(a.MaterialIDs, cp.Assist.Command.ConfirmItems) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "学者、羽毛或宝玉进度已变，请重新确认"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == radishTradeID || cp.Assist.Command.ID == radishTradeID {
		if cp.Program != cp.Assist.Command.ID || cp.Step != 1 || !sameIntSet(cp.Assist.Command.ConfirmItems, []int{19703, 12093}) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "园丁兑换确认已失效，请重新启动"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == radishID {
		if cp.Assist.Command.ID != radishID || cp.Step < 1 || cp.Step > 3 || cp.Step == 3 && !w.hasWhiteRadish(e) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "白萝卜或断点已变化，请重新核对任务进度"})
			return
		}
		mode := assistFreshStart
		if cp.Step == 3 {
			mode = assistRadishReturn
		}
		task, outcome = w.startAssistDestinationAt(e, cp.Assist.Command, nil, nil, mode)
	} else if garunaTask(cp.Program) || garunaTask(cp.Assist.Command.ID) {
		a, r := w.oreEntry(e, cp.Program)
		if r.fromKui || cp.Program != cp.Assist.Command.ID || a.Reason != "" || cp.Step != int(r.stage) || cp.Assist.Command.GoldLimit != r.budget {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "矿石、送信方向或费用有变，请重新确认"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == sadonID || cp.Assist.Command.ID == sadonID {
		a, p := w.sadonEntry(e)
		if cp.Program != cp.Assist.Command.ID || a.Reason != "" || cp.Step != int(p) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "传家宝或足迹有变化，请重新确认"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == rexID || cp.Assist.Command.ID == rexID {
		a, p := w.rexEntry(e)
		if p == rexFlight || cp.Program != cp.Assist.Command.ID || a.Reason != "" || cp.Step != int(p) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "采矿进度已变化，请重新确认"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == janID || cp.Assist.Command.ID == janID {
		entry, phase := w.janEntry(e)
		if cp.Program != cp.Assist.Command.ID || phase == 0 || cp.Step != int(phase) || !sameIntSet(cp.Assist.Command.ConfirmItems, entry.MaterialIDs) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "强恩任务或持有物已改变，请重新确认"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)

	} else if cp.Program == goayaMailID || cp.Assist.Command.ID == goayaMailID {
		phase, _ := w.mailProgress(e)
		if cp.Program != cp.Assist.Command.ID || phase == 0 || cp.Step != int(phase) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "送信任务或持有物已改变，请重新确认"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)

	} else if cp.Program == haroID || cp.Assist.Command.ID == haroID {
		entry, phase := w.haroEntry(e)
		if cp.Program != cp.Assist.Command.ID || phase == 0 || cp.Step != int(phase) || !sameIntSet(cp.Assist.Command.ConfirmItems, entry.MaterialIDs) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "草药任务或持有物已改变，请重新确认"})
			return
		}
		task, outcome = w.startAssistTask(e, cp.Assist.Command)
	} else if cp.Program == jotA || cp.Program == jotB {
		// No proof and the signup stone share a material prompt. Never let
		// loss of the stone turn a saved trip into another signup.
		entry, run := w.jotEntry(e)
		cmd := cp.Assist.Command
		// A legacy save can be made after walking back to a completed
		// stop while paused. Its coordinates alone cannot authorize takeoff.
		legacy := cp.Assist.RouteHash == ""
		mismatch := legacy && (run.fly || run.withoutSpare) || !legacy && cp.Assist.RouteHash != run.checkpointKey()
		if mismatch || cp.Program != cmd.ID || entry.ID != cp.Program || run.next < 0 || cp.Step != run.next+1 || jotPendingFlight(run.branch, run.next, cp.Floor, cp.X, cp.Y) != run.fly {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "环岛任务石或返村进度已改变，请重新确认"})
			return
		}
		// Legacy checkpoints named the single feather only once. With the
		// same stone and side of the flight, the number of uses is unchanged.
		if legacy && len(cmd.ConfirmItems) == 2 && cmd.ConfirmItems[1] == 13063 && len(run.flights) > 1 && !slices.Contains(run.flights, 13043) && cmd.ConfirmItems[0] == entry.MaterialIDs[0] {
			cmd.ConfirmItems = entry.MaterialIDs
		}
		if !slices.Equal(cmd.ConfirmItems, entry.MaterialIDs) {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "环岛羽毛已变化，请重新确认"})
			return
		}
		task, outcome = w.startAssistTask(e, cmd)
	} else if sotVerifiedWalk(cp.Assist.Command.ID) || sotVerifiedWalk(cp.Program) {
		if cp.Program == sotApproach {
			if reason := w.sotApproachBlock(e, true); reason != "" {
				clear()
				e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: reason})
				return
			}
		}
		a := cp.Assist
		d, ok := w.playerTrainingDestination(a.Command.ID)
		if !ok || d.program == nil || d.script == nil || cp.Program != a.Command.ID || d.program.ID != cp.Program ||
			a.RouteHash == "" || a.RouteHash != assistPlanRouteHash(d) || a.TrainingStep < -1 ||
			a.TrainingStep > len(d.script.Steps) || cp.Step != max(1, a.TrainingStep+1) ||
			cp.Floor != e.floor || cp.X != e.x || cp.Y != e.y {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "萨岛路线、步骤或位置已变，请重新核对"})
			return
		}
		task, outcome = w.startAssistDestinationAt(e, a.Command, nil, nil, assistSOTWalkResume)
	} else if _, ok := villageCrossings[cp.Assist.Command.ID]; ok {
		task, outcome = w.restartVillageCrossing(e, cp)
	} else {
		// A changed route must not reinterpret a saved cursor as permission
		// to skip a newly inserted pause. Old unordered cursors may be -1.
		a := cp.Assist
		d, _ := w.playerTrainingDestination(a.Command.ID)
		if d.petPair {
			if a.boundPair.ride == nil || a.boundPair.battle == nil {
				clear()
				e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "无法确认原骑宠和战宠，请重新选择后再开始同练"})
				return
			}
			if a.boundPair != w.selectedTrainingPair(e) {
				e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "checkpoint", Step: cp.Step,
					Detail: "同练已暂停，请恢复原骑宠和战宠后再继续，或放弃断点重新选择"})
				return
			}
		}
		if a.RouteHash != "" || routeNeedsPlayer(d.script) {
			if !routeNeedsPlayer(d.script) || cp.Program != a.Command.ID || a.RouteHash != assistPlanRouteHash(d) ||
				a.TrainingStep < 0 || a.TrainingStep > len(d.script.Steps) || cp.Step != a.TrainingStep+1 {
				clear()
				e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "暂停路线或步骤已变更，请从头开始"})
				return
			}
		}
		if isSOTPurchase(cp.Assist.Command.ID) {
			_, next := sotProgress(e)
			if w.sotReturnGroup(e, sotShop(next, e.floor)) {
				clear()
				e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "已有同村集体羽毛，仍需补购请重新确认"})
				return
			}
		}
		command := cp.Assist.Command
		resetCaveTicketApproval(&command)
		resetMMSupplyApproval(&command)
		if command.ID == marjuApproachID || command.ID == playerQuestPrefix+marjuPlan {
			// Older checkpoints can still carry the original approval.
			command.ConfirmGold, command.GoldLimit = false, 0
		}
		task, outcome = w.startAssistTask(e, command)
	}
	if task == nil {
		// Only a task that no longer exists loses its checkpoint. A refused
		// start (a missing feather, the budget, a confirmation) keeps it, so
		// the player can prepare and press 继续 again (#659).
		if outcome.Reason == assistReasonUnknownTask {
			clear()
			e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: "无法从断点继续：" + outcome.Detail})
			return
		}
		w.presentAssistCheckpoint(e, cp) // the refusal named what to prepare; offer 继续 again
		return
	}
	// Keep the paid cursor durable through repeated reconnects. A crash
	// before the next logout must not lose the walk or restore a fare.
	if _, ok := villageCrossings[cp.Program]; ok && task.training != nil && task.training.budget == 0 {
		e.assistOffer = nil
		e.assistCheckpointStored = true
		// A position save can be newer than the last checkpoint. Use the
		// native route's current-map lookup for the remaining walking steps.
		task.training.strictOrder = false
	} else {
		clear()
	}
	task.resumed = cp
	detail := fmt.Sprintf("从断点第 %d 步继续", cp.Step)
	if t := task.training; t != nil {
		// The route step is checked against the current map on the next
		// executor tick (nativeTrainingRouteStep), so a wrong place
		// falls back to the nearest step of the route.
		t.step = cp.Assist.TrainingStep
	} else if cp.questChanged(e) {
		detail = "离线期间任务进度有变化，按当前进度继续"
	}
	task.sendStatus(e, "running", detail, true)
}

// discardAssistCheckpoint answers the panel's "放弃".
func (w *World) discardAssistCheckpoint(e *entity) {
	if e.assistOffer == nil && !e.assistCheckpointStored {
		return
	}
	e.assistOffer = nil
	e.assistCheckpointStored = false
	w.storeAssistCheckpoint(e.id, nil)
}

// noteAssistRoute keeps the panel route's current line (step 1-based; 0
// when the route ended).
func (w *World) noteAssistRoute(e *entity, id string, step int, hash string) {
	if step <= 0 {
		e.assistRoute, e.assistRouteResumed = nil, nil
		return
	}
	if offer := e.assistOffer; offer != nil && !(offer.Assist.Route && offer.Program == id) {
		e.assistOffer = nil // the player started something else
	}
	e.assistRoute = w.routeCheckpoint(e, id, step, hash)
}

func assistPlanRouteHash(d residentTrainingDestination) string {
	data, err := json.Marshal(d.script)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// The first leg's starting floor no longer applies after a map transition.
// Recheck the exact saved leg instead. No paid or resource-consuming restart.
func (w *World) restartAssistPlan(e *entity, cp *scriptCheckpoint) (*playerAssistTask, assistTaskResult) {
	refuse := func(detail string) (*playerAssistTask, assistTaskResult) {
		e.client.Send(&proto.AssistTaskStatus{ID: cp.Program, Title: cp.Title, State: "stopped", Detail: detail})
		return nil, assistTaskResult{State: assistTaskFailed, Reason: assistReasonUnavailable, Detail: detail}
	}
	a := cp.Assist
	plan := w.previewAssistScriptParts(e, a.Parts)
	d := plan.destination
	if e.aiActor != nil || len(a.Parts) < 2 || plan.Gap != "" || d.script == nil || plan.Preview.GoldBudget != 0 ||
		cp.Program != playerTrainingID(d) || a.Command.ID != d.program.ID || a.RouteHash == "" || a.RouteHash != assistPlanRouteHash(d) {
		return refuse("连做路线已变更或不可用，请重新预览")
	}
	n := a.TrainingStep
	if n < 0 || n > len(d.script.Steps) || cp.Step != n+1 {
		return refuse("连做步骤已失效，请重新预览")
	}
	floor := d.floor
	if n < len(d.script.Steps) {
		floor = d.script.Steps[n].Floor
	}
	if e.floor != floor {
		return refuse("请先回到断点步骤所在的地图")
	}
	if _, detail := w.playerTrainingObstruction(e, d); detail != "" {
		return refuse(detail)
	}
	task, result := w.startAssistTaskDestination(e, proto.AssistTaskControl{ID: d.program.ID}, nil, &d)
	if task != nil {
		task.training.chain = plan.segments
	}
	return task, result
}

// Keep existing flight keys. Only a fresh, explicitly ticketless final walk
// can resume without a spare after leaving the village.
func (r jotRun) checkpointKey() string {
	if r.withoutSpare {
		return "jot:0:walk"
	}
	return fmt.Sprintf("jot:%d", len(r.flights))
}
