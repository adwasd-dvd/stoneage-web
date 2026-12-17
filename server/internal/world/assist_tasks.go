package world

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const playerQuestPrefix = "quest:"

type playerAssistTask struct {
	dream                   *dreamTrip
	meng                    *mengRun
	mine                    *mineRun
	cedarWood               int
	gems                    *gemTrip
	sotWellJourney          bool // Resident started the C11 well walk with its matching stone.
	ranch                   *ranchTrip
	radishPicked            bool
	ore                     *oreTrip
	sadon                   sadonPhase
	sadonBattle             bool
	rex                     rexPhase
	rexChallenged           bool
	jan                     *janRun
	mail                    mailPhase
	haro                    haroPhase
	jot                     *jotRun
	sot                     bool
	sotAttempted            bool
	sotHadGroup             bool
	lastProtection          bool
	experienceScript        *experienceScript
	kind                    assistTaskKind // what the player or resident asked for; fixed at start
	plan                    activities.Plan
	fiveBrothersReward      int // selected menu row, 1-based
	caveCampaign            bool
	heroCampaign            bool
	training                *playerAssistTraining
	capture                 *playerAssistCapture
	journey                 *learnedAssistRoute
	rebirth                 *playerAssistRebirth
	care                    *playerAssistCare
	practice                activityPracticeSelection
	goldRemaining           int
	transitVehicle          *entity
	state, detail           string
	reason                  assistTaskReason
	recoveryHold            assistTaskReason
	residentFieldRecovery   fieldRecovery
	encounterRecovery       encounterRecoveryState
	ticket                  string
	ticketPrompt            string
	route                   activities.Route
	hasRoute                bool
	waypoint                int
	goal                    aiWaypoint
	path                    []int
	pathFloor, pathX, pathY int
	retryAt                 time.Time
	nextEncounter           time.Time
	residentUntil           time.Time
	answering               bool
	confirmCaveFeather      bool
	confirmHekiseiSpace     bool
	confirmTravelTicket     bool
	travelTicketTo          int
	marlonTicketID          int
	releasedGuard           *assistGuardWait      // only during the tick that releases this pause
	resume                  assistResumeCondition // set while paused; zero waits for a decision
	gap                     *scriptShortfall      // set while paused on a missing item (script_gaps.go)
	gapView                 gapView
	after                   *gapFollowUp            // a fill order: what continues when it ends
	start                   proto.AssistTaskControl // the start request, kept for a checkpoint (#659)
	resumed                 *scriptCheckpoint       // the checkpoint this task continues
	help                    assistHelpState
}

type assistTaskState string

const (
	assistTaskRunning   assistTaskState = "running"
	assistTaskPaused    assistTaskState = "paused"
	assistTaskFailed    assistTaskState = "failed"
	assistTaskCompleted assistTaskState = "completed"
)

type assistTaskReason string

const (
	assistReasonUnavailable  assistTaskReason = "unavailable"
	assistReasonUnknownTask  assistTaskReason = "unknown_task"
	assistReasonTaskActive   assistTaskReason = "task_active"
	assistReasonBusy         assistTaskReason = "busy"
	assistReasonGuardBusy    assistTaskReason = "guard_busy"
	assistReasonOccupied     assistTaskReason = "occupied_tile"
	assistReasonConfirmation assistTaskReason = "confirmation_required"
	assistReasonBudget       assistTaskReason = "insufficient_budget"
	assistReasonPlayerHP     assistTaskReason = "player_hp"
	assistReasonPetHP        assistTaskReason = "pet_hp"
	assistReasonPetLoyalty   assistTaskReason = "pet_loyalty"
	assistReasonPetRequired  assistTaskReason = "pet_required"
	assistReasonMissingItem  assistTaskReason = "missing_item"
	assistReasonBagFull      assistTaskReason = "bag_full"
	assistReasonPath         assistTaskReason = "path_unreachable"
	assistReasonBattleLost   assistTaskReason = "battle_lost"
	assistReasonNPC          assistTaskReason = "npc_condition"
	assistReasonAction       assistTaskReason = "action_required"
	assistReasonStopped      assistTaskReason = "stopped"
	assistReasonFailed       assistTaskReason = "execution_failed"
)

type assistTaskResult struct {
	State assistTaskState
	// An encounter recovery pause reports the low-HP trigger. The resume
	// condition can still depend on the player or an active or ridden pet.
	Reason assistTaskReason
	Detail string
}

// result must be read on the world loop. A caller may keep the handle after the
// executor releases it from the entity to read the terminal result.
func (task *playerAssistTask) result() assistTaskResult {
	state := assistTaskFailed
	switch task.state {
	case "running":
		if task.recoveryHold != "" {
			return assistTaskResult{State: assistTaskPaused, Reason: task.recoveryHold, Detail: "等待耐久恢复到遇敌阈值"}
		}
		state = assistTaskRunning
	case "paused":
		state = assistTaskPaused
	case "done":
		state = assistTaskCompleted
	}
	return assistTaskResult{State: state, Reason: task.reason, Detail: task.detail}
}

func sameIntSet(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for _, value := range want {
		if countIntValue(got, value) != 1 {
			return false
		}
	}
	return true
}

func playerAssistReclaimingWindStone(e *entity, plan activities.Plan) bool {
	return plan.ID == heroWindStonePlan && e.eventDone(57)
}

func playerAssistNeedsPetConfirmation(e *entity, plan activities.Plan) bool {
	return plan.Reward.SpendPet > 0 && !playerAssistReclaimingWindStone(e, plan)
}

func (w *World) playerAssistSpendItems(e *entity, plan activities.Plan) []int {
	if plan.ID == marjuPlan && e.eventDone(37) {
		return nil
	}
	if plan.ID == yamPlan && e.eventDone(3) {
		return []int{2423}
	}
	if playerAssistReclaimingWindStone(e, plan) {
		return nil
	}
	if plan.ID == heroWaterStonePlan && (e.eventDone(55) || e.eventNow(56) || e.eventNow(67) || w.hasItem(e, 2474)) {
		return slices.DeleteFunc(slices.Clone(plan.Reward.SpendItems), func(item int) bool { return item == 2471 })
	}
	if plan.ID == heroFireStonePlan {
		// The route and both native key exchanges are specific to this quest.
		// A resumed run only needs approval for the material it still holds.
		switch {
		case w.hasItem(e, 18562):
			return []int{18562}
		case w.hasItem(e, 18561):
			return []int{18561}
		}
	}
	return plan.Reward.SpendItems
}

func playerAssistPlan(id string) (activities.Plan, bool) {
	name, ok := strings.CutPrefix(id, playerQuestPrefix)
	if !ok {
		return activities.Plan{}, false
	}
	if name == marlonFlightID {
		return marlonFlight, true
	}
	i := slices.IndexFunc(residentActivities, func(plan activities.Plan) bool { return plan.ID == name })
	if i < 0 {
		return activities.Plan{}, false
	}
	return residentActivities[i], true
}

func (task *playerAssistTask) sendStatus(e *entity, state, detail string, force bool) {
	protect := false
	if t := task.training; state == "running" && t != nil && t.destination.script != nil {
		route := t.destination.script
		if t.step >= len(route.Steps) || t.area != 0 {
			protect = route.ProtectDestination
		} else if t.step >= 0 {
			protect = route.Steps[t.step].ProtectPoint
		}
	}
	if !force && task.state == state && task.detail == detail && task.lastProtection == protect {
		return
	}
	task.lastProtection = protect
	task.state, task.detail = state, detail
	if state == "running" || state == "done" {
		task.reason = ""
	}
	if state != "paused" {
		task.ticket, task.ticketPrompt = "", ""
		task.resume = assistResumeCondition{}
		task.gap, task.gapView = nil, gapView{}
	}
	id, title := task.identity()
	status := &proto.AssistTaskStatus{ProtectPoint: protect, ID: id, Title: title, State: state, Detail: detail, Ticket: task.ticket}
	if state == "paused" {
		// During a capture or delivery pause RouteHash identifies this particular
		// ticket prompt. Checkpoint messages use their own route fingerprint.
		status.RouteHash = task.ticketPrompt
		status.PauseKind = string(task.reason)
		status.HelpID = task.help.pauseID
		if task.resume.auto() {
			status.Resume = "满足条件后自动继续：" + task.resume.describe()
		}
		if task.gap != nil {
			v := task.gapView
			status.Gaps, status.FillItems, status.FillGold, status.FillOrder = v.gaps, v.fillItems, v.fillGold, v.fillOrder
		}
	}
	e.client.Send(status)
}

// identity is the catalog id and title the panel knows the task by.
func (task *playerAssistTask) identity() (id, title string) {
	id, title = playerQuestPrefix+task.plan.ID, task.plan.Title
	if task.caveCampaign {
		id, title = caveCampaignID, caveCampaignTitle
	} else if task.heroCampaign {
		id, title = heroCampaignID, heroCampaignTitle
	} else if task.capture != nil {
		id, title = task.capture.spot.assistID(), "捕捉 "+task.capture.targetName()
	} else if task.training != nil {
		id, title = playerTrainingID(task.training.destination), task.training.destination.name
	} else if task.rebirth != nil {
		if task.rebirth.chain {
			return darkChainID, darkChainTitle
		}
		id, title = residentRebirthScript.ID, residentRebirthScript.Title
	} else if task.experienceScript != nil {
		id, title = task.experienceScript.program.ID, task.experienceScript.program.Title
	} else if task.care != nil {
		script := careScriptFor(task.care.kind)
		id, title = script.ID, script.Title
	} else if task.journey != nil {
		id, title = task.journey.ID, task.journey.Title
	}
	return id, title
}

func (w *World) AssistTaskControl(charID int, command proto.AssistTaskControl) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.aiActor != nil {
			return
		}
		task := e.assistTask
		switch command.Action {
		case "start":
			if task != nil {
				task.sendStatus(e, task.state, task.detail, true)
				return
			}
			if _, outcome := w.startAssistTask(e, command); outcome.Reason == assistReasonUnknownTask {
				e.client.Send(&proto.AssistTaskStatus{ID: command.ID, State: "stopped", Detail: outcome.Detail})
			}
		case "doctor-walk":
			if task != nil && task.state == "paused" && task.capture != nil && task.capture.approach != nil && task.capture.approach.flight && e.floor == 2000 &&
				task.ticketPrompt != "" && task.ticketPrompt == command.RouteHash && !command.ConfirmTicket {
				task.capture.approach = &doctorApproach{exit: 2000, road: doctorMarinaRoad}
				task.confirmTravelTicket = false
				w.resumePlayerAssistTask(e, task, "保留羽毛，改从渔村步行到愿藏桥")
			}
		case "sig-flag-start", "sig-flag-stop":
			w.controlSigHunt(e, task, command.Action == "sig-flag-start")
		case "fill":
			// Buy what is missing through the resupply script, then start
			// the entry, or continue the task paused on the gap.
			switch {
			case task == nil:
				w.fillThenStart(e, command)
			case task.state == "paused" && task.gap != nil:
				w.fillPausedGap(e, task, command)
			default:
				task.sendStatus(e, task.state, task.detail, true)
			}
		case "pause":
			w.pausePlayerAssist(e, assistPause{kind: assistReasonUser, reason: "已暂停"})
		case "resume":
			if task != nil && task.state == "paused" {
				if task.rebirth != nil && task.rebirth.chain && task.reason == darkConsent {
					if command.ConfirmRebirth == "" || command.ConfirmRebirth != task.detail {
						return
					}
					task.rebirth.approval = command.ConfirmRebirth
				}
				if command.ConfirmTicket && task.requiresTicketPrompt() && task.ticket != "" && (task.ticketPrompt == "" || command.RouteHash != task.ticketPrompt) {
					task.sendStatus(e, "paused", task.detail, true)
					return
				}
				if command.ConfirmTicket && (!task.requiresTicketPrompt() || task.ticket != "") {
					task.confirmCaveFeather = true
					task.confirmTravelTicket = true
					if task.training != nil {
						task.training.confirmTicket = true
					}
				}
				if !task.heroCampaign && (task.plan.ID == heroFireStonePlan || task.plan.ID == heroFourStonesPlan) && command.ConfirmGold {
					task.goldRemaining = max(0, min(command.GoldLimit, w.playerAssistQuestGoldQuote(e, task.plan), e.char.Gold))
				}
				w.resumePlayerAssistTask(e, task, "从当前地图和任务进度继续")
			}
		case "stop":
			w.cancelAssistTask(e, task)
		case "resume_checkpoint":
			w.resumeAssistCheckpoint(e)
		case "discard_checkpoint":
			w.discardAssistCheckpoint(e)
		case "checkpoint":
			w.noteAssistRoute(e, command.ID, command.Step, command.RouteHash)
		}
	})
}

// cancelAssistTask runs on the world loop. The handle must still belong to
// this entity so a delayed cancellation cannot stop a replacement task.
func (w *World) cancelAssistTask(e *entity, task *playerAssistTask) bool {
	if e == nil || task == nil || w.players[e.id] != e || e.assistTask != task {
		return false
	}
	task.reason = assistReasonStopped
	w.finishPlayerAssistTask(e, "stopped", "已停止，已完成的任务步骤会保留")
	return true
}

// startAssistTask runs on the world loop. The caller authorizes the listed
// resources in command. Action is unused. The resident's cash reserve and
// debt are protected even if the caller provides a larger gold limit.
func (w *World) startAssistTask(e *entity, command proto.AssistTaskControl) (*playerAssistTask, assistTaskResult) {
	return w.startAssistTaskGoal(e, command, nil)
}

// startAssistTaskGoal also runs a training destination as a goal segment
// (assist_goal.go). A program's own goal takes precedence.
func (w *World) startAssistTaskGoal(e *entity, command proto.AssistTaskControl, goal *activities.GoalCondition) (*playerAssistTask, assistTaskResult) {
	return w.startAssistTaskDestination(e, command, goal, nil)
}

func (w *World) startAssistTaskDestination(e *entity, command proto.AssistTaskControl, goal *activities.GoalCondition, planned *residentTrainingDestination) (*playerAssistTask, assistTaskResult) {
	return w.startAssistDestinationAt(e, command, goal, planned, assistFreshStart)
}

type assistStartMode uint8

const (
	assistFreshStart assistStartMode = iota
	assistPaidCrossing
	assistRadishReturn
	assistSOTWalkResume
)

func (w *World) startAssistDestinationAt(e *entity, command proto.AssistTaskControl, goal *activities.GoalCondition, planned *residentTrainingDestination, mode assistStartMode) (*playerAssistTask, assistTaskResult) {
	paidCrossing := mode == assistPaidCrossing
	if e == nil || w.players[e.id] != e || e.aiActor != nil && e.aiActor.resident == nil {
		return nil, assistTaskResult{State: assistTaskFailed, Reason: assistReasonUnavailable, Detail: "角色无法启动辅助"}
	}
	if e.assistTask != nil || e.aiActor != nil && e.aiActor.resident.script != nil {
		return nil, assistTaskResult{State: assistTaskFailed, Reason: assistReasonTaskActive, Detail: "已有脚本在执行"}
	}
	if e.aiActor != nil {
		command.GoldLimit = max(0, min(command.GoldLimit, w.residentDiscretionaryGold(e)))
	}
	var experience *experienceScript
	var plan activities.Plan
	var destination residentTrainingDestination
	var spot babyHuntSpot
	var name string
	var journey learnedAssistRoute
	var care careKind
	var quest, training, capture, learned, rebirth, caveCampaign, heroCampaign bool
	if planned != nil {
		destination, training = *planned, true
	} else {
		plan, quest = playerAssistPlan(command.ID)
		destination, training = w.playerTrainingDestination(command.ID)
		spot, name, capture = w.playerCaptureDestination(command.ID)
		journey, learned = w.learnedJourneys[command.ID]
		learned = learned && journey.Practice == nil
		rebirth = command.ID == residentRebirthScript.ID || (command.ID == darkChainID && e.aiActor == nil)
		caveCampaign = command.ID == caveCampaignID
		heroCampaign = command.ID == heroCampaignID
		care = careScriptKind(command.ID)
		experience = w.experienceScriptByID(command.ID)
	}
	ore := planned == nil && garunaTask(command.ID)
	gems := planned == nil && (command.ID == dreamTripID || command.ID == antelopeID || command.ID == mengID || command.ID == mineID || command.ID == cedarID || command.ID == gemsID || dragonChoice(command.ID) != nil)
	dragonReturn := planned == nil && command.ID == dragonReturnID
	prize := planned == nil && command.ID == compassPrizeID
	sadon := planned == nil && command.ID == sadonID
	rex := planned == nil && command.ID == rexID
	jan := planned == nil && command.ID == janID
	mail := planned == nil && command.ID == goayaMailID
	haro := planned == nil && command.ID == haroID
	sot := planned == nil && strings.HasPrefix(command.ID, sotPrefix)
	jot := planned == nil && (command.ID == jotA || command.ID == jotB)
	radish := planned == nil && (command.ID == radishID || command.ID == radishTradeID)
	ranch := planned == nil && command.ID == ranchID
	if !gems && !dragonReturn && !prize && !ranch && !ore && !sadon && !rex && !jan && !mail && !haro && !radish && !sot && !jot && !quest && !training && !rebirth && !capture && !learned && !caveCampaign && !heroCampaign && care == 0 && experience == nil {
		return nil, assistTaskResult{State: assistTaskFailed, Reason: assistReasonUnknownTask, Detail: "没有这个原生脚本"}
	}
	task := &playerAssistTask{plan: plan, caveCampaign: caveCampaign, heroCampaign: heroCampaign, experienceScript: experience,
		confirmCaveFeather: command.ConfirmTicket, confirmTravelTicket: command.ConfirmTicket,
		kind: declaredAssistTaskKind(capture, rebirth, caveCampaign || heroCampaign, learned, quest || gems || dragonReturn || prize || ranch || sot || jot || ore || sadon || rex || jan || mail || haro || radish, training)}
	if ranch {
		task.plan = activities.Plan{ID: "ranch-blue", Title: ranchTitle, Solo: true, EscapeWild: true}
		task.ranch = w.newRanchTrip(e)
		task.ranch.until = w.now().Add(45 * time.Minute)
		if !isResident(e) || task.ranch.ticket != 0 {
			a := w.ranchEntry(e)
			if !sameIntSet(command.ConfirmItems, a.MaterialIDs) || task.ranch.ticket != 0 && !command.ConfirmTicket {
				return nil, task.rejectStart(e, assistReasonConfirmation, "请核对调查证明书和本次入场所需羽毛")
			}
		}
		if why := w.ranchGap(e, task.ranch); why != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, why)
		}
	}
	if radish && command.ID == radishTradeID {
		task.plan = activities.Plan{ID: "eden-radish-trade", Title: radishTradeTitle, EscapeWild: true, Solo: true}
		if why := w.radishTradeGap(e); why != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, why)
		}
		if !sameIntSet(command.ConfirmItems, []int{19703, 12093}) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认消耗白萝卜（19703）和柯奥产的红萝卜（12093）各一根。")
		}
	} else if radish {
		task.plan = activities.Plan{ID: "eden-white-radish", Title: radishTitle, EscapeWild: true, Solo: true}
		if mode == assistRadishReturn {
			if !w.hasWhiteRadish(e) || e.floor != 7000 || e.party != nil {
				return nil, task.rejectStart(e, assistReasonUnavailable, "请携带白萝卜单人回到伊甸园")
			}
			task.radishPicked = true
		} else if reason := w.radishGap(e); reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, reason)
		}
	}
	if ore {
		a, r := w.oreEntry(e, command.ID)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !sameIntSet(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请核对送信方向和矿石")
		}
		if a.GoldBudget > 0 && (!command.ConfirmGold || command.GoldLimit < a.GoldBudget || !isResident(e) && command.GoldLimit != a.GoldBudget) {
			return nil, task.rejectStart(e, assistReasonBudget, "请重新确认矿石和贝壳费用")
		}
		task.plan = activities.Plan{ID: command.ID[len(playerQuestPrefix):], Title: a.Title, Solo: true, EscapeWild: true}
		task.ore = &r
		task.goldRemaining = a.GoldBudget
	}
	if gems && command.ID == dreamTripID {
		a, event := w.dreamTripEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !slices.Equal(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认交出一件先见之光")
		}
		task.dream = &dreamTrip{event: event, hasLight: w.hasItem(e, 2603), index: -1}
		task.plan = activities.Plan{ID: "dream-trip", Title: a.Title, Solo: true, EscapeWild: true}
	} else if gems && command.ID == antelopeID {
		a, trip := w.antelopePlan(e)
		if a.Reason != "" || trip == nil {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !slices.Equal(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认原镜、真实之眼和羽毛")
		}
		if command.GoldLimit < a.GoldBudget || !isResident(e) && command.GoldLimit != a.GoldBudget || a.GoldBudget > 0 && !command.ConfirmGold {
			return nil, task.rejectStart(e, assistReasonBudget, "请核对黄金羚羊羽毛费用")
		}
		task.gems = trip
		task.goldRemaining = a.GoldBudget
		task.plan = activities.Plan{ID: "golden-antelope", Title: a.Title, Solo: true, EscapeWild: true}
	} else if gems && command.ID == mengID {
		a, m := w.mengPlan(e)
		if a.Reason != "" || m == nil {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !slices.Equal(a.MaterialIDs, command.ConfirmItems) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认羽毛和保护石")
		}
		if command.GoldLimit < a.GoldBudget || !isResident(e) && command.GoldLimit != a.GoldBudget || a.GoldBudget > 0 && !command.ConfirmGold {
			return nil, task.rejectStart(e, assistReasonBudget, "请重新确认羽毛费用")
		}
		task.meng = m
		task.goldRemaining = a.GoldBudget
		task.plan = activities.Plan{ID: "meng-cave", Title: a.Title, Solo: true, EscapeWild: true}
	} else if gems && command.ID == mineID {
		a := w.mineEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !slices.Equal(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认交出五份矿石")
		}
		if command.GoldLimit < a.GoldBudget || !isResident(e) && command.GoldLimit != a.GoldBudget || a.GoldBudget > 0 && !command.ConfirmGold {
			return nil, task.rejectStart(e, assistReasonBudget, "请重新确认采石权利书费用")
		}
		task.mine = &mineRun{ore: w.countItem(e, 2471), book: w.hasItem(e, 2477)}
		task.goldRemaining = a.GoldBudget
		task.plan = activities.Plan{ID: "mine-certificate", Title: a.Title, Solo: true, EscapeWild: true}
	} else if gems && command.ID == cedarID {
		a := w.cedarEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !slices.Equal(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认交出许可证和十四份木材")
		}
		task.cedarWood = w.countItem(e, 2468)
		task.plan = activities.Plan{ID: "cedar-bracelet", Title: a.Title, Solo: true, EscapeWild: true}
	} else if d := dragonChoice(command.ID); gems && d != nil {
		a, trip := w.dragonEntry(e, d)
		if a.Reason != "" || trip == nil {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !slices.Equal(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认交出三玉和龙之魅笛换"+d.name)
		}
		task.gems = trip
		task.plan = activities.Plan{ID: command.ID[len(playerQuestPrefix):], Title: a.Title, Event: 17, Solo: true, EscapeWild: true}
	} else if gems {
		a, trip := w.gemEntry(e)
		if a.Reason != "" || trip == nil {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !slices.Equal(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请核对四宝玉和本次所需羽毛")
		}
		task.gems = trip
		task.plan = activities.Plan{ID: "four-gems", Title: a.Title, Event: 45, Solo: true, EscapeWild: true}
	}
	if dragonReturn {
		a := w.dragonReturnEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !slices.Equal(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认消耗一张加加村单人羽毛")
		}
		task.plan = activities.Plan{ID: "dragon-return", Title: a.Title, Solo: true}
	}
	if prize {
		a := w.compassPrizeEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !sameIntSet(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请单独确认石像兑奖所需的四种勾玉")
		}
		task.plan = activities.Plan{ID: "compass-prize", Title: a.Title, Solo: true, EscapeWild: true}
	}
	if sadon {
		a, p := w.sadonEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !sameIntSet(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请核对萨顿家的三宝和足迹")
		}
		task.plan = activities.Plan{ID: "sadon", Title: a.Title, Event: 13, Solo: true, EscapeWild: true}
		task.sadon = p
	}
	if rex {
		a, p := w.rexEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !sameIntSet(command.ConfirmItems, a.MaterialIDs) {
			if p == rexFlight {
				return nil, task.rejectStart(e, assistReasonConfirmation, "请核对达那村单人羽毛和采矿材料")
			}
			return nil, task.rejectStart(e, assistReasonConfirmation, "请核对采矿证、矿石、参加证和权利书")
		}
		task.plan = activities.Plan{ID: "rex-mine", Title: a.Title, Event: 27, Solo: true, EscapeWild: true}
		task.rex = p
	}
	if jan {
		a, p := w.janEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		confirmed := sameIntSet(command.ConfirmItems, a.MaterialIDs)
		departure := w.janDepartureFloor(e)
		if departure != 0 {
			// Two flights may consume the same item ID twice.
			confirmed = slices.Equal(command.ConfirmItems, a.MaterialIDs)
		}
		if !confirmed {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请核对花、发饰、返村羽毛和信件")
		}
		if a.GoldBudget > 0 && (!command.ConfirmTicket || !command.ConfirmGold || command.GoldLimit < a.GoldBudget) {
			return nil, task.rejectStart(e, assistReasonBudget, "请确认购买单人羽毛的费用")
		}
		task.plan = activities.Plan{ID: "jan-family", Title: a.Title, Event: 21, Solo: true, EscapeWild: true}
		task.jan = &janRun{phase: p, departureFloor: departure}
		task.goldRemaining = a.GoldBudget
	}
	if mail {
		a, p := w.goayaMailEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !sameIntSet(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认送信要交出的物品")
		}
		task.plan = activities.Plan{ID: "goaya-mail", Title: a.Title, Event: 8, EscapeWild: true, Solo: true}
		task.mail = p
	}
	if haro {
		a, phase := w.haroEntry(e)
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !w.haroReady(e, phase) {
			return nil, task.rejectStart(e, assistReasonUnavailable, "请检查草药任务数据")
		}
		if !sameIntSet(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认香草及返程羽毛消耗")
		}
		if a.GoldBudget > 0 && (!command.ConfirmTicket || !command.ConfirmGold || command.GoldLimit < a.GoldBudget) {
			return nil, task.rejectStart(e, assistReasonBudget, "请确认购买羽毛的费用")
		}
		task.plan = activities.Plan{ID: "haro-herb", Title: a.Title, Event: 1, EscapeWild: true, Solo: true}
		task.haro, task.goldRemaining = phase, a.GoldBudget
	}
	if sot {
		a := w.sotEntry(e)
		if command.ID == sotCHotelOnly {
			a = w.sotCHotelOnlyEntry(e)
		}
		if isSOTPurchase(command.ID) {
			a = w.sotReturnEntry(e)
			_, next := sotProgress(e)
			task.sotHadGroup = w.sotReturnGroup(e, sotShop(next, e.floor))
			if !command.ConfirmGold || command.GoldLimit < sotReturnPrice {
				return nil, task.rejectStart(e, assistReasonConfirmation, "请确认花 2000 石币补购一张返程羽毛")
			}
			task.goldRemaining = a.GoldBudget
		}
		if command.ID != a.ID {
			return nil, task.rejectStart(e, assistReasonUnavailable, "萨岛检查石或分线已变，请刷新脚本")
		}
		if a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, a.Reason)
		}
		if !sameIntSet(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认交出当前萨岛检查石")
		}
		task.plan = activities.Plan{ID: a.ID[len(playerQuestPrefix):], Title: a.Title, EscapeWild: true, Solo: true}
		task.sot = true
	}
	if jot {
		a, r := w.jotEntry(e)
		if a.ID != command.ID || a.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, "请重新核对分线："+a.Reason)
		}
		if !slices.Equal(command.ConfirmItems, a.MaterialIDs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请确认任务石及羽毛消耗")
		}
		if a.GoldBudget > 0 && (!command.ConfirmGold || command.GoldLimit < a.GoldBudget) {
			return nil, task.rejectStart(e, assistReasonBudget, "请确认羽毛补货预算")
		}
		task.plan = activities.Plan{ID: a.ID[len(playerQuestPrefix):], Title: a.Title, EscapeWild: true, Solo: true}
		task.jot, task.goldRemaining = &r, a.GoldBudget
	}
	if heroCampaign {
		entry := w.playerHeroCampaignEntry(e)
		switch {
		case entry.Reason != "":
			return nil, task.rejectStart(e, assistReasonUnavailable, entry.Reason)
		case entry.ConfirmPet && !command.ConfirmPet:
			return nil, task.rejectStart(e, assistReasonConfirmation, "请先确认连做任务中会交付的任务宠物")
		case !sameIntSet(command.ConfirmItems, entry.MaterialIDs):
			return nil, task.rejectStart(e, assistReasonConfirmation, "请先确认连做任务列出的材料")
		}
		if command.ConfirmGold {
			task.goldRemaining = max(0, min(command.GoldLimit, entry.GoldBudget))
		}
		if min(task.goldRemaining, e.char.Gold) < w.heroCampaignFareQuote(e) {
			return nil, task.rejectStart(e, assistReasonBudget, "请先确认并备足剩余原生航线的石币费用")
		}
	}
	if experience != nil {
		if outcome := w.startExperienceSupply(e, task, command); outcome.State != "" {
			return nil, outcome
		}
	}
	if care != 0 {
		if outcome := w.startCareTask(e, task, care, command); outcome.State != "" {
			return nil, outcome
		}
	}
	if caveCampaign {
		entry := w.playerCaveCampaignEntry(e)
		task.confirmHekiseiSpace = e.aiActor == nil && command.StartAnyway && entry.StartAnyway && entry.Reason == hekiseiStackAdvice
		if entry.Reason != "" && !(entry.StartAnyway && command.StartAnyway && e.aiActor == nil) {
			return nil, task.rejectStart(e, assistReasonUnavailable, entry.Reason)
		}
	}
	if learned {
		task.journey = &journey
		if reason := w.playerJourneyEntry(e, journey).Reason; reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, reason)
		}
	}
	if capture {
		task.capture = &playerAssistCapture{spot: spot, name: name}
		if spot == doctorKatanSpot {
			task.capture.approach = w.newDoctorApproach(e)
			task.confirmTravelTicket = false
		}
		if code, reason := w.playerCaptureCheck(e, spot, command.StartAnyway); code != "" {
			return nil, task.rejectStart(e, code, reason)
		}
		if needs := captureNeeds[spot.temp]; len(needs) > 0 && !sameIntSet(command.ConfirmItems, needs) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请先确认捕捉时会消耗的原生道具")
		}
		if approach, ok := w.playerCaptureApproach(e, spot); ok {
			task.training = &playerAssistTraining{destination: approach, step: -1, confirmTicket: command.ConfirmTicket && playerTrainingTicket(e, approach) != 20593}
		}
	}
	if rebirth && command.ID == darkChainID {
		task.rebirth = &playerAssistRebirth{from: e.char.Trans, chain: true}
	} else if rebirth {
		task.rebirth = &playerAssistRebirth{from: e.char.Trans, pets: characterRebirthPets(e)}
		entry := w.playerAssistRebirthEntry(e)
		if entry.Reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, entry.Reason)
		}
		if command.ConfirmRebirth == "" || command.ConfirmRebirth != entry.Rebirth {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请重新确认本次人物转生及交付宠物")
		}
	}
	if training {
		var budget int
		if !paidCrossing && destination.script != nil && isSeaPass(destination.script.ID) {
			if !command.ConfirmGold || command.GoldLimit < seaPassFare {
				return nil, task.rejectStart(e, assistReasonConfirmation, "请先确认通行费 300 石币")
			}
			if e.char.Gold < seaPassFare {
				return nil, task.rejectStart(e, assistReasonBudget, "通行费需要 300 石币")
			}
			if e.party != nil {
				return nil, task.rejectStart(e, assistReasonUnavailable, "请先离队，关卡仅允许单人通行")
			}
		}
		if !paidCrossing && destination.script != nil && command.ConfirmGold {
			budget = destination.script.TravelBudget
			if playerTrainingFeather(e, destination) > 0 || destination.craft != nil {
				budget = max(0, min(command.GoldLimit, e.char.Gold))
			}
		}
		if e.aiActor != nil {
			budget = min(budget, command.GoldLimit)
		}
		task.training = &playerAssistTraining{destination: destination, step: -1, budget: budget, confirmTicket: command.ConfirmTicket}
		manual := routeNeedsPlayer(destination.script)
		if manual && e.aiActor != nil && !w.residentTransferPausesReady(e, planned) && (planned != nil || !w.residentEquipmentRoute(e, destination.program)) {
			return nil, task.rejectStart(e, assistReasonUnavailable, "这条路线需要玩家手动继续")
		}
		// Even if already at the destination, never jump past a manual handoff.
		if planned != nil || manual {
			task.training.strictOrder = true
			task.training.step = 0
		}
		// A verified checkpoint resumes in place. New C9 detours and late D walks must
		// begin at their original departure.
		if reason := w.abuDepartureReason(e, destination.program); reason != "" {
			return nil, task.rejectStart(e, assistReasonUnavailable, reason)
		}
		if p := destination.program; p != nil && sotVerifiedWalk(p.ID) && mode != assistSOTWalkResume && !w.sotDWalkStart(e, p.ID) {
			return nil, task.rejectStart(e, assistReasonUnavailable, "请从对应检查站、村庄或查罕胜利落点开始带路")
		}
		anyway := command.StartAnyway && e.aiActor == nil && planned == nil && goal == nil
		if code, detail := w.script2StartBlock(e, destination, anyway); !paidCrossing && code != "" {
			return nil, task.rejectStart(e, code, detail)
		}
		if anyway && playerSpaceAdvice(e, destination) && w.freeBagSlots(e) < destination.script.MinFreeBag {
			task.training.destination = destination.withoutSpaceAdvice()
		}
		if e.aiActor == nil && planned == nil && e.char.Level < destination.level {
			if !w.playerRouteLevelAdvice(e, destination) || goal != nil {
				return nil, task.rejectStart(e, assistReasonUnavailable, w.playerTrainingBlock(e, destination))
			}
			if !anyway {
				return nil, task.rejectStart(e, assistReasonConfirmation, w.playerTrainingBlock(e, destination))
			}
			// Later ticks recheck this private copy, including location and supplies.
			task.training.destination.level = 0
		}
		if destination.program != nil && destination.program.Goal != nil {
			goal = destination.program.Goal
		}
		if goal != nil {
			if err := goal.Validate(); err != nil {
				return nil, task.rejectStart(e, assistReasonUnavailable, "目标段无效："+err.Error())
			}
			if code, detail := w.assistGoalStartBlock(e, destination, *goal); code != "" {
				return nil, task.rejectStart(e, code, detail)
			}
			task.training.goal = w.newAssistGoal(e, *goal)
		}
		if destination.program != nil && (planned == nil || w.aiActorsScript(destination.program.ID) == destination.program) {
			task.training.entryAt, task.training.entryGold, task.training.entryItems = w.now(), e.char.Gold, residentScriptItemCounts(e)
		}
		if destination.craft != nil && (!command.ConfirmCraft ||
			(playerTrainingFeather(e, destination) > 0 || w.craftNeedsExcursion(e, destination)) && !command.ConfirmTicket) {
			return nil, task.rejectStart(e, assistReasonConfirmation, "请先确认本次采购和单次材料加工")
		}
	}
	if quest && playerAssistNeedsPetConfirmation(e, plan) && !command.ConfirmPet {
		return nil, task.rejectStart(e, assistReasonConfirmation, "请先确认任务会交付指定宠物")
	}
	if spendItems := w.playerAssistSpendItems(e, plan); quest && len(spendItems) > 0 && !sameIntSet(command.ConfirmItems, spendItems) {
		return nil, task.rejectStart(e, assistReasonConfirmation, "请先确认任务会消耗列出的关键材料")
	}
	if quest && !w.nativeActivityComplete(e, plan) {
		if questApproachOnly(e, plan) {
			p := w.questWalkPreview(e, plan)
			if !command.StartAnyway || !p.ready {
				return nil, task.rejectStart(e, assistReasonUnavailable, p.reason)
			}
		}
		// A route that cannot be continued past the next door is not started (#660).
		if step, ok := w.playerActivityStep(e, plan); ok && step.Blocked == "" {
			task.confirmHekiseiSpace = e.aiActor == nil && command.StartAnyway && !questApproachOnly(e, plan) && w.hekiseiStackShortfall(e, plan, step)
			if _, blocked := w.activityStartGaps(e, plan, step, e.char.Gold); blocked != "" {
				return nil, task.rejectStart(e, assistReasonUnavailable, blocked)
			}
		}
	}
	if quest {
		// The original permit route authorizes only the eventual Jaja flight.
		// Starting at Gido's house adds a leg with its own in-world prompt.
		if plan.ID == "forestry-permit" && command.ConfirmTicket {
			task.travelTicketTo = 3000
		}
		quote := w.playerAssistQuestGoldQuote(e, plan)
		if command.ConfirmGold {
			task.goldRemaining = max(0, min(command.GoldLimit, quote, e.char.Gold))
		}
		if (plan.ID == heroFireStonePlan || plan.ID == heroFourStonesPlan) && task.goldRemaining < quote {
			return nil, task.rejectStart(e, assistReasonBudget, "请先确认并备足原生航线的石币费用")
		}
	}
	if e.busy() || e.isFollower() || e.window != nil {
		return nil, task.rejectStart(e, assistReasonBusy, "请结束当前交互并回到可自由活动的地图")
	}
	if e.aiActor != nil {
		task.residentFieldRecovery = basicResidentFieldRecovery()
		task.residentFieldRecovery.setEncounterThresholds(40, 80)
	}
	e.assist.stopStationary()
	task.start = command
	// Only a successful start supersedes an unanswered same-task offer.
	if (gems || radish || haro || mail || jan || sadon || rex || ore) && e.aiActor == nil {
		e.supersededLoginProgram = command.ID
		if e.assistOffer != nil && e.assistOffer.Program == command.ID {
			w.discardAssistCheckpoint(e)
		}
	}
	if e.aiActor == nil && (e.assistOffer == nil || e.assistOffer.Program != task.start.ID) {
		e.assistOffer = nil // a different task replaces the unanswered offer
	}
	e.assistTask = task
	w.dropResidentDecisionQuestion(e)
	task.sendStatus(e, "running", "读取角色的任务进度", true)
	return task, task.result()
}

func (task *playerAssistTask) rejectStart(e *entity, reason assistTaskReason, detail string) assistTaskResult {
	task.reason = reason
	task.sendStatus(e, "stopped", detail, true)
	return task.result()
}

func (task *playerAssistTask) requiresTicketPrompt() bool {
	return task.capture != nil || deliveryPlan(task.plan.ID) || task.travelTicketTo != 0
}

func (w *World) pausePlayerAssistForFeather(e *entity, destination int, reason string) {
	w.pausePlayerAssistForTicket(e, "前往"+w.assistFloorName(destination)+"的精灵羽毛（消耗 1 张）", reason)
}

func (w *World) pausePlayerAssistForTicket(e *entity, ticket, reason string) {
	if task := e.assistTask; task != nil && task.state == "running" {
		task.ticket = ticket
		if task.requiresTicketPrompt() {
			task.ticketPrompt = rand.Text()
		}
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, reason)
	}
}

// pausePlayerAssistTask pauses for a reason that needs a decision.
func (w *World) pausePlayerAssistTask(e *entity, detail string) {
	w.pausePlayerAssistTaskFor(e, assistReasonAction, detail)
}

// pausePlayerAssistTaskFor pauses with a reason code and no resume condition.
func (w *World) pausePlayerAssistTaskFor(e *entity, code assistTaskReason, reason string) {
	w.pausePlayerAssist(e, assistPause{kind: code, reason: reason})
}

// pausePlayerAssistUntil pauses until the condition holds, then the task
// continues without a resume command.
func (w *World) pausePlayerAssistUntil(e *entity, code assistTaskReason, reason string, resume assistResumeCondition) {
	w.pausePlayerAssist(e, assistPause{kind: code, reason: reason, resume: resume})
}

func (w *World) pausePlayerAssist(e *entity, pause assistPause) {
	reason, code := pause.reason, pause.kind
	if task := e.assistTask; task != nil && task.state == "paused" && code == assistReasonUser && task.resume.auto() {
		// The player's own pause takes over an automatic one, so the task no
		// longer continues by itself when the old condition clears.
		task.help.clearPause()
		task.reason, task.resume = code, assistResumeCondition{}
		task.sendStatus(e, "paused", reason, true)
		return
	}
	if task := e.assistTask; task != nil && task.state == "running" {
		task.reason = code
		if task.capture != nil && task.training != nil {
			task.training.confirmTicket = false
		}
		if !task.residentUntil.IsZero() {
			if task.answering {
				e.window = nil
			}
			w.finishPlayerAssistTask(e, "stopped", reason)
			return
		}
		delete(w.assistWalks, e)
		task.path = nil
		task.resume = pause.resume
		if code == assistReasonPlayerHP && (pause.resume.charHP > 0 || pause.resume.encounterHP > 0) && isResident(e) {
			if run := e.aiActor.resident.sharedAssist; run != nil && run.task == task && w.shinzoHelperReturning(e, run) {
				task.resume.helperUntil = w.now().Add(residentSharedAssistPatience)
			}
		}
		w.pauseAssistGoal(task)
		w.noteAssistHelpPause(e, task)
		task.sendStatus(e, "paused", reason, false)
	}
}

func (w *World) resumePlayerAssistTask(e *entity, task *playerAssistTask, detail string) {
	if task.radishPicked && task.reason == assistReasonUser {
		if gap := radishResumeGap(e); gap != "" {
			task.sendStatus(e, "paused", gap, true)
			return
		}
	}
	if task.training != nil {
		if task.detail == toothPrompt && task.training.atToothGuard() {
			return
		}
		if b := task.training.sceneryBattle(); b != nil && task.detail == b.prompt && (e.fight != nil || b.guard(w, e, b.point) != nil) {
			return
		}
	}
	if m := task.dream; m != nil {
		// A manual move can cross a portal even without changing floors.
		m.retreat = aiWaypoint{}
		m.road, m.index = "", -1
		m.passed = false
	}
	task.help.clearPause()
	task.path = nil
	if task.resume.tile == nil || !task.resume.tile.valid(w, e) {
		task.hasRoute = false
	}
	w.resumeAssistGoal(e, task)
	if task.capture != nil {
		task.capture.startedAt, task.nextEncounter = time.Time{}, time.Time{}
	}
	task.sendStatus(e, "running", detail, true)
}

func (w *World) finishPlayerAssistTask(e *entity, state, reason string) {
	if t := e.assistTask; t != nil && t.ranch != nil && e.window != nil && e.window.exchange != nil && e.window.exchange.ranch == t.ranch {
		w.dismissWindow(e)
	}
	if e.window != nil && e.window.npc == 0 && (e.window.seq == fiveBrothersRewardSeq || e.window.seq == fiveBrothersConfirmSeq) {
		w.dismissWindow(e)
	}
	delete(w.assistWalks, e)
	if task := e.assistTask; task != nil {
		task.help.clearPause()
		task.practice.restore(w, e)
		if state == "stopped" && task.reason == "" {
			task.reason = assistReasonFailed
		}
		if _, cross := villageCrossings[task.start.ID]; cross && state == "done" && e.aiActor == nil && task.training != nil && task.training.budget == 0 {
			if err := w.finishPaidCrossing(e); err != nil {
				w.pausePlayerAssistTaskFor(e, assistReasonPath, "已到村，终点存档未完成，保留已付费断点。请稍后点继续。")
				return
			}
			e.assistCheckpointStored = false
			e.assistOffer = nil
		}
		if t := task.training; state == "done" && t != nil && t.destination.program != nil && t.entryItems != nil {
			minutes := w.now().Sub(t.entryAt).Minutes()
			if !playerAssistTransport(t.destination) {
				minutes = 0 // the training wins are not part of the route's declared time
			}
			if note := w.noteScriptContractRun(t.destination.program, measureScriptRun(e, t.entryGold, t.entryItems, minutes)); note != "" {
				reason += " · " + note
			}
		}
		task.sendStatus(e, state, reason, true)
		if _, ok := villageCrossings[task.start.ID]; ok && e.aiActor == nil && e.assistCheckpointStored && e.assistOffer == nil {
			w.discardAssistCheckpoint(e)
		}
		e.assistTask = nil
		if task.after != nil {
			if original := task.after.resume; isResident(e) && original != nil {
				spent := task.care.supply.spent
				if t := original.training; t != nil {
					t.budget = max(0, t.budget-spent)
					if t.goal != nil && t.goal.cond.Gold > 0 {
						t.goal.spent += spent
					}
				} else {
					original.goldRemaining = max(0, original.goldRemaining-spent)
				}
				w.recordAIProfile(e.aiActor, "脚本求助补给回执", reason)
			}
			w.afterGapFill(e, task.after, state, reason)
			if q := task.after.help; q != nil && q.stats != nil && task.care.supply.spent == q.plan.FillGold {
				q.stats.Executed++
				if original := task.after.resume; state == "done" && e.assistTask == original && original.state == "running" {
					original.help.progress = q
				}
			}
		}
		if !task.residentUntil.IsZero() {
			if state == "done" {
				e.aiActor.resident.stall = residentStall{}
			}
			w.recordAIProfile(e.aiActor, "脱困助手结果", task.journey.Title+" · "+reason)
			w.saveAIActor(e)
		}
	}
}

func (w *World) tickPlayerAssistTasks() {
	for _, e := range w.players {
		if task := e.assistTask; task != nil && !residentPacesTask(e, task) {
			delete(w.assistWalks, e)
			w.advanceAssistTask(e, task)
		}
	}
}

// residentPacesTask reports a task the resident advances on its own paced
// step (a care script), so it walks at the resident's usual speed.
func residentPacesTask(e *entity, task *playerAssistTask) bool {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	run := e.aiActor.resident.sharedAssist
	return run != nil && run.care != 0 && run.task == task
}

// advanceAssistTask is one executor tick for one character.
func (w *World) advanceAssistTask(e *entity, task *playerAssistTask) {
	if task.state == "paused" && task.reason == sigHunting {
		w.tickSigHunt(e, task)
		return
	}
	if task.state == "paused" && task.resume.guard != nil && !task.resume.guard.valid(w, e) {
		task.resume = assistResumeCondition{}
		task.sendStatus(e, "paused", "挑战等候已结束，请核对位置和任务后手动继续", true)
		return
	}
	if task.state == "paused" && task.resume.tile != nil && !task.resume.tile.valid(w, e) {
		task.resume = assistResumeCondition{}
		task.sendStatus(e, "paused", "等候已结束，请核对位置后手动继续", true)
		return
	}
	if task.state == "paused" && w.assistResumeMet(e, task.resume) {
		// Recheck the original battle step under this same world tick.
		// A competing challenger must not restart the 30-second wait.
		guard := task.resume.guard
		if guard != nil && w.now().Before(task.retryAt) {
			return
		}
		w.resumePlayerAssistTask(e, task, "条件已满足，自动继续："+task.resume.describe())
		if guard == nil {
			return
		}
		task.releasedGuard = guard
		defer func() { task.releasedGuard = nil }()
	}
	if task.state != "running" || w.now().Before(task.retryAt) {
		return
	}
	if !task.residentUntil.IsZero() && !w.now().Before(task.residentUntil) {
		w.finishPlayerAssistTask(e, "stopped", "超过两分钟仍未完成原生任务步骤")
		return
	}
	if e.aiActor != nil && e.aiActor.resident != nil && task.residentUntil.IsZero() {
		spendable := w.residentDiscretionaryGold(e)
		task.goldRemaining = min(task.goldRemaining, spendable)
		if task.training != nil {
			task.training.budget = min(task.training.budget, spendable)
		}
	}
	w.stepPlayerAssistTask(e, task)
}

func (w *World) stepPlayerAssistTask(e *entity, task *playerAssistTask) {
	if e.fight != nil || w.battleScreenOpen(e) {
		task.sendStatus(e, "running", "等待战斗结束", false)
		return
	}
	if task.transitVehicle != nil {
		if e.party != nil && e.party.leader() == task.transitVehicle {
			task.sendStatus(e, "running", "乘搭原生航线，等待到站下机", false)
			return
		}
		task.transitVehicle = nil
	}
	if task.ranch != nil && task.ranch.offered && !task.ranch.certified && e.window != nil && e.window.exchange != nil && e.window.exchange.ranch == task.ranch {
		if !w.now().Before(task.ranch.until) {
			w.finishPlayerAssistTask(e, "stopped", "换证确认超时，保留宠物")
		}
		return
	}
	if task.dream == nil && task.meng == nil && task.mine == nil && task.start.ID != cedarID && task.gems == nil && task.start.ID != dragonReturnID && task.start.ID != compassPrizeID && task.ranch == nil && task.ore == nil && task.sadon == 0 && task.rex == 0 && task.jan == nil && task.mail == 0 && task.haro == 0 && task.start.ID != radishID && task.start.ID != radishTradeID && !task.sot && task.jot == nil && !task.caveCampaign && !task.heroCampaign && task.capture == nil && task.training == nil && task.rebirth == nil && task.journey == nil && task.care == nil && w.nativeActivityComplete(e, task.plan) {
		w.finishPlayerAssistTask(e, "done", "原生任务已完成")
		return
	}
	if e.busy() || e.isFollower() || e.window != nil {
		w.pausePlayerAssistUntil(e, assistReasonBusy, "请完成当前交互后继续", assistResumeCondition{free: true})
		return
	}
	if task.ranch != nil {
		w.stepRanch(e, task)
		return
	}
	if task.start.ID == radishID || task.start.ID == radishTradeID {
		w.stepRadish(e, task)
		return
	}
	if task.ore != nil {
		w.stepOre(e, task)
		return
	}
	if task.dream != nil {
		w.stepDreamTrip(e, task)
		return
	}
	if task.meng != nil {
		w.stepMeng(e, task)
		return
	}
	if task.mine != nil {
		w.stepMine(e, task)
		return
	}
	if task.start.ID == cedarID {
		w.stepCedar(e, task)
		return
	}
	if task.gems != nil {
		if task.start.ID == antelopeID {
			w.stepAntelope(e, task)
			return
		}
		if d := dragonChoice(task.start.ID); d != nil {
			w.stepDragon(e, task, d)
		} else {
			w.stepGems(e, task)
		}
		return
	}
	if task.start.ID == dragonReturnID {
		w.stepDragonReturn(e)
		return
	}
	if task.start.ID == compassPrizeID {
		w.stepCompassPrize(e, task)
		return
	}
	if task.sadon != 0 {
		w.stepSadon(e, task)
		return
	}
	if task.rex != 0 {
		w.stepRex(e, task)
		return
	}
	if task.jan != nil {
		w.stepJan(e, task)
		return
	}
	if task.mail != 0 {
		w.stepGoayaMail(e, task)
		return
	}
	if task.haro != 0 {
		w.stepHaro(e, task)
		return
	}
	if task.sot {
		w.stepSOT(e, task)
		return
	}
	if task.jot != nil {
		w.stepJOT(e, task)
		return
	}
	if task.capture != nil {
		w.stepPlayerAssistCapture(e, task)
		return
	}
	if task.training != nil {
		w.stepPlayerAssistTraining(e, task)
		return
	}
	if task.journey != nil {
		w.stepPlayerJourney(e, task)
		return
	}
	if task.rebirth != nil {
		w.stepPlayerAssistRebirth(e, task)
		return
	}
	if task.care != nil {
		w.stepPlayerAssistCare(e, task)
		return
	}
	var step activities.Step
	if task.heroCampaign {
		plan, found := w.nextHeroCampaignPlan(e)
		if !found {
			w.finishPlayerAssistTask(e, "done", "四圣石委托已完成")
			return
		}
		if task.plan.ID != plan.ID {
			task.practice.restore(w, e)
			task.plan = plan
			task.hasRoute, task.path = false, nil
		}
		step = w.playerHeroCampaignStep(e, plan)
	} else if task.caveCampaign {
		plan, found := w.nextCaveCampaignPlan(e)
		if !found {
			w.finishPlayerAssistTask(e, "done", "四座精灵洞窟的原生任务均已完成")
			return
		}
		if task.plan.ID != plan.ID {
			task.plan = plan
			task.hasRoute, task.path = false, nil
		}
		if e.eventDone(4) && task.start.StartAnyway && questApproachOnly(e, plan) {
			maxHP, _ := w.maxHPMP(e)
			if below := max(35, e.assist.healHP); e.char.HP >= 0 && e.char.HP*100 < maxHP*below {
				w.pausePlayerAssistTask(e, "人物体力不足，回复后继续四大洞窟")
				return
			}
			w.stepQuestApproach(e, task)
			return
		}
		step = w.playerCaveCampaignStep(e, plan)
		if step.Blocked == "" {
			maxHP, _ := w.maxHPMP(e)
			if below := max(35, e.assist.healHP); e.char.HP >= 0 && e.char.HP*100 < maxHP*below {
				if !w.tickAssistRecovery(e) {
					w.pausePlayerAssistUntil(e, assistReasonPlayerHP, "人物体力不足，回复后继续四大洞窟",
						assistResumeCondition{charHP: e.assistResumePercent(below)})
				}
				return
			}
		}
	} else {
		if w.stepQuestApproach(e, task) {
			return
		}
		var ok bool
		step, ok = w.playerActivityStep(e, task.plan)
		if !ok {
			w.pausePlayerAssistTask(e, w.playerAssistUnavailable(e, task.plan))
			return
		}
	}
	w.stepPlayerNativeActivity(e, task, step)
}

func (w *World) stepPlayerNativeActivity(e *entity, task *playerAssistTask, step activities.Step) {
	if step.Blocked == "" && step.Target.Action == fiveBrothersRewardAction {
		if task.fiveBrothersReward == 0 {
			w.openFiveBrothersRewards(e)
			return
		}
		step = fiveBrothersRewards[task.fiveBrothersReward-1].apply(step)
	}
	step = w.protectPlayerQuestFeather(e, step)
	if !task.confirmHekiseiSpace && w.hekiseiStackShortfall(e, task.plan, step) {
		step.Blocked = "碧青接任务需要两格空位，叠放的羽毛使用后仍占一格。请再腾一格后继续。"
	}
	task.help.target = step.Target
	if step.Blocked != "" {
		if step.Blocked == activities.WaitForDaylightReason {
			task.retryAt = w.now().Add(10 * time.Second)
			task.sendStatus(e, "running", step.Task+" · "+step.Blocked, false)
			return
		}

		if step.Lack != nil {
			w.pausePlayerAssistForItem(e, *step.Lack, step.Blocked)
			return
		}
		w.pausePlayerAssistTask(e, step.Blocked)
		return
	}
	detail := step.Task
	if task.caveCampaign || task.heroCampaign {
		detail = task.plan.Title + " · " + detail
	}
	route := step.Target
	if route.PracticePet == 0 {
		task.practice.restore(w, e)
	}
	if step.PlanID != "" && step.PlanID != task.plan.ID && w.stepPlayerLearnedSubplanWalk(e, task, step) {
		return
	}
	if route.PracticePet == 0 {
		task.sendStatus(e, "running", detail, false)
	}
	switch route.Action {
	case caveDepartureFeather:
		w.usePlayerCaveDeparture(e, task, route.To)
	case "record":
		if !w.returnHome(e) {
			w.pausePlayerAssistTask(e, "无法使用原生返回记录点")
		}
	case "feather":
		if task.caveCampaign {
			w.usePlayerCaveDeparture(e, task, route.To)
			return
		}
		// The permit may run as a subplan of the water stone. Once the
		// new flight is requested, never reuse its approval for a reroute.
		newLeg := step.PlanID == "forestry-permit" && route.To == 3300
		if (deliveryPlan(task.plan.ID) || task.plan.ID == "forestry-permit" || newLeg || task.travelTicketTo != 0) && task.travelTicketTo != route.To {
			task.confirmTravelTicket = false
			task.travelTicketTo = route.To
		}
		if task.plan.ID == marlonFlightID && !w.confirmMarlonFlight(e, task) {
			return
		}
		if !task.confirmTravelTicket {
			w.pausePlayerAssistForFeather(e, route.To, "前往"+w.assistFloorName(route.To)+"需要消耗 1 张精灵羽毛，请确认后继续")
			return
		}
		slot, item := w.residentScriptNamedItem(e, fmt.Sprintf("feather:%d", route.To))
		if item == nil {
			w.pausePlayerAssistForItem(e, activities.ContractItem{Name: fmt.Sprintf("feather:%d", route.To)}, "缺少到目的地的羽毛")
			return
		}
		// Approving the first flight does not authorize the next destination.
		if task.requiresTicketPrompt() {
			task.confirmTravelTicket = false
		}
		w.useAssistHelpFeather(e, task, slot, item, route.To)
		if e.floor != route.To {
			w.pausePlayerAssistTask(e, "原生羽毛未能到达预定地点")
		}
	case "walk":
		goal := aiWaypoint{x: route.At[0], y: route.At[1], exitFloor: route.To}
		w.walkPlayerAssistRoute(e, task, route, goal)
	case "encounter":
		if !w.activityEncounterEnabled(e, route) {
			w.pausePlayerAssistTask(e, "此处无法进行任务遇敌，请核对线路和驱魔状态")
			return
		}
		if route.PracticePet > 0 && !w.atActivityPractice(e, route.Encounter) {
			task.practice.restore(w, e)
		} else if route.PracticePet > 0 {
			if ready, reason := w.prepareActivityPracticePet(e, route.PracticePet, &task.practice); !ready {
				if reason != "" {
					w.pausePlayerAssistTask(e, reason)
				}
				return
			}
		}
		goal := aiWaypoint{x: route.At[0], y: route.At[1]}
		if route.PracticePet > 0 {
			if !goal.reached(e.x, e.y) && w.stepPlayerLearnedPractice(e, task, step) {
				return
			}
			task.sendStatus(e, "running", detail, false)
		}
		if !goal.reached(e.x, e.y) {
			task.nextEncounter = time.Time{}
			w.walkPlayerAssistRoute(e, task, route, goal)
			return
		}
		w.assistStationary(e, &task.nextEncounter)
	case "vehicle":
		vehicle, ready := w.activityVehicle(route)
		if vehicle == nil {
			w.pausePlayerAssistTask(e, "找不到配置中的原生航线")
			return
		}
		if vehicle.bus.stone > task.goldRemaining {
			w.pausePlayerAssistTask(e, "请确认这段原生航线的石币费用")
			return
		}
		goal := aiWaypoint{x: route.At[0], y: route.At[1], radius: 1}
		if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, task, route, goal)
			return
		}
		if !ready {
			task.sendStatus(e, "running", "等待原生航班到站", false)
			task.retryAt = w.now().Add(2 * time.Second)
			return
		}
		spent, reason := w.boardActivityVehicle(e, vehicle, task.goldRemaining)
		if reason != "" {
			w.pausePlayerAssistTask(e, reason)
			return
		}
		task.goldRemaining -= spent
		task.transitVehicle = vehicle
	case "buy":
		offer := w.activityShopOffer(route)
		if offer.shop == nil || offer.good.price > task.goldRemaining {
			w.pausePlayerAssistTask(e, "请确认已授权的石币预算与权利书柜台报价")
			return
		}
		goal := residentCounter(offer.shop)
		if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, task, route, goal)
			return
		}
		if !w.buyActivityShopItem(e, offer) {
			w.pausePlayerAssistTask(e, "柜台无法出售任务物品，请检查道具栏、石币和声望")
			return
		}
		task.goldRemaining -= offer.good.price
	case "exchange", "gate", "battle", "heal-pets", "charm-pet":
		npc := w.residentActivityNPC(route)
		if npc == nil {
			w.pausePlayerAssistTaskFor(e, assistReasonNPC, "当前地图找不到该步骤的原生 NPC")
			return
		}
		goal := aiWaypoint{x: npc.x, y: npc.y, radius: 1}
		if route.Counter {
			goal = residentCounter(npc)
		}
		if route.Action == "heal-pets" {
			goal.radius, goal.counter = healerRange(npc), true
		} else if route.Action == "charm-pet" {
			goal = charmNPCGoal(npc)
		}
		if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, task, route, goal)
			return
		}
		switch route.Action {
		case "heal-pets":
			w.healActivityPets(e, npc)
		case "charm-pet":
			spent, reason := w.buyActivityPracticeCharm(e, npc, task.goldRemaining)
			if reason != "" {
				w.pausePlayerAssistTask(e, reason)
				return
			}
			task.goldRemaining -= spent
		default:
			w.answerPlayerAssistNPC(e, task, step, npc)
		}
	default:
		w.pausePlayerAssistTask(e, "这一步需要玩家手动处理")
	}
}

func (w *World) playerAssistUnavailable(e *entity, plan activities.Plan) string {
	if strings.HasPrefix(plan.ID, "dream-deliver-") {
		switch {
		case !e.eventNow(plan.Event):
			return "请先向村中的老人领取先见之光，再选择对应次数的送信任务"
		case !w.hasItem(e, 2603):
			return "缺少先见之光，请先找村中的老人"
		default:
			return "请先按日间或夜间路线到达守卫前。战胜后可在仙人一侧继续交付"
		}
	}
	if plan.ID == "dream-light" {
		switch {
		case !e.eventDone(4):
			return "自动领取前三次委托需要完成成人礼。其他委托请直接与村中的老人对话"
		case e.eventDone(32) && e.eventDone(33) && e.eventDone(34):
			return "前三次送信已完成，后续委托请直接与村中的老人对话"
		default:
			return "请先运行梦幻洞窟带路，到村中的老人面前再领取先见之光"
		}
	}
	if e.char.Level < plan.Level {
		return fmt.Sprintf("需要达到 %d 级", plan.Level)
	}
	if plan.ID == heroFourStonesPlan && e.eventNow(64) {
		for _, id := range plan.Reward.SpendItems {
			if !w.hasItem(e, id) {
				return "请先收齐岩、涛、炎、岚四颗圣石"
			}
		}
	}
	if (plan.ID == heroFireStonePlan || plan.ID == heroFourStonesPlan) && !e.eventNow(64) {
		return "请先完成英雄岛前传，再向玛丽娜丝接下四圣石委托"
	}
	if !e.eventNow(plan.Event) && !plan.EntryReady(e.eventDone) {
		if plan.ID == "hekisei-cave" {
			return "请先完成成人礼和其余三座精灵洞窟之一"
		}
		return "请先完成前置任务"
	}
	return "当前进度或位置没有可走的任务步骤，请到任务入口，或完成前置条件后继续"
}

func (w *World) walkPlayerAssistRoute(e *entity, task *playerAssistTask, route activities.Route, goal aiWaypoint) {
	w.walkPlayerAssistRouteStep(e, task, route, goal, nil)
}

func (w *World) walkPlayerAssistRouteStep(e *entity, task *playerAssistTask, route activities.Route, end aiWaypoint, onWarp func()) {
	nextStep := func() { w.walkPlayerAssistRouteStep(e, task, route, end, onWarp) }
	paced := humanAssistWalk(e, task)
	if paced {
		if at := e.lastStep.Add(w.assistWalkGap()); w.now().Before(at) {
			w.queueAssistWalk(e, task, at, nextStep)
			return
		}
	}
	if route.Floor != e.floor {
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "角色所在地图与路线不符")
		return
	}
	if route.Mobile && len(route.Checkpoints) > 0 {
		route.At = activities.Point{end.x, end.y}
	}
	points := questRouteWaypoints(route, end)
	if !task.hasRoute || !samePlayerAssistRoute(route, task.route) {
		task.hasRoute, task.route = true, route
		task.waypoint = w.questStartWaypoint(e, route, points, end)
	}
	for task.waypoint < len(points)-1 && points[task.waypoint].reached(e.x, e.y) {
		task.waypoint++
	}
	goal := points[task.waypoint]
	if task.goal != goal || task.pathFloor != e.floor || task.pathX != e.x || task.pathY != e.y || len(task.path) == 0 {
		task.goal = goal
		task.path = w.aiResidentPath(e, goal)
	}
	if len(task.path) == 0 {
		if goal.exitFloor > 0 && goal.reached(e.x, e.y) {
			// A character may have loaded standing on the exit. Move off before stepping back onto it.
			for dir, offset := range MOVE {
				x, y := e.x+offset[0], e.y+offset[1]
				if w.aiWalkable(e.floor, x, y) {
					task.path = []int{dir}
					break
				}
			}
		}
		if len(task.path) == 0 {
			if w.waitForAssistTile(e, task, route, goal) {
				return
			}
			w.pausePlayerAssistTaskFor(e, assistReasonPath, fmt.Sprintf("无法走到 (%d,%d)，可手动绕过障碍后继续", goal.x, goal.y))
			return
		}
	}
	floor, x, y := e.floor, e.x, e.y
	dir := task.path[0]
	nx, ny := x+MOVE[dir][0], y+MOVE[dir][1]
	// A player can move onto the last cell after the path was cached.
	if goal.x == nx && goal.y == ny && w.waitForAssistTile(e, task, route, goal) {
		return
	}
	// A guard can return while following a cached path.
	if task.training != nil {
		if b := task.training.sceneryBattle(); b != nil && b.guard(w, e, activities.Point{nx, ny}) != nil {
			w.pausePlayerAssistTaskFor(e, assistReasonUser, b.prompt)
			return
		}
	}
	if w.blockingBridgeGuard(floor, nx, ny) != nil {
		w.pausePlayerAssistTaskFor(e, assistReasonUser, bridgePrompt)
		return
	}
	warp, portal := w.game.WarpAt(floor, nx, ny)
	if reason := w.warpClosedReason(warp); portal && reason != "" {
		// A queued human step may straddle a clock change. Let the trip pick
		// the open door next tick instead of waiting at yesterday's entrance.
		if task.dream != nil && e.floor == 400 && (warp.ToFloor == 41 || warp.ToFloor == 42) {
			task.path = nil
			task.hasRoute = false
			return
		}
		w.pauseAssistForWarpTime(e, reason+"，开放后可继续")
		return
	}
	if goal.office && (portal || goal.reached(nx, ny)) {
		var allowed bool
		warp, allowed = w.scriptExit(e, warp, goal.exitFloor)
		if !portal || !goal.reached(nx, ny) || !allowed || warp.Free == "" {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "林务局入口条件变化，请核对单人状态、任务进度和命令书")
			return
		}
	}
	w.movePlayer(e, x, y, dir)
	if e.floor != floor || e.x != x || e.y != y {
		landed := portal && goal.x == nx && goal.y == ny && warp.ToFloor == e.floor && warp.ToX == e.x && warp.ToY == e.y
		task.helpMoved(e, route, goal, assistRoutePoint{floor, x, y}, landed)
		if portal && paced {
			task.path = nil
		} else {
			task.path = task.path[1:]
			task.pathFloor, task.pathX, task.pathY = e.floor, e.x, e.y
		}
		if e.floor == floor && !(portal && paced) {
			e.client.Send(&proto.ObjMove{ID: e.id, X: e.x, Y: e.y, Dir: e.dir})
		}
		if portal && onWarp != nil {
			onWarp()
		}
		if paced && !portal && (task.waypoint < len(points)-1 || !end.reached(e.x, e.y)) && e.fight == nil &&
			(task.training == nil || w.game.Battle == nil ||
				w.game.Battle.AreaAt(floor, x, y) == w.game.Battle.AreaAt(e.floor, e.x, e.y)) {
			w.queueAssistWalk(e, task, e.lastStep.Add(w.assistWalkGap()), nextStep)
		}
	} else if paced {
		// A newly blocked step is corrected by movePlayer. Replan on the
		// regular actor tick instead of retrying the same step at walk speed.
		task.path = nil
	}
}

func samePlayerAssistRoute(a, b activities.Route) bool {
	return a.Floor == b.Floor && a.To == b.To && a.At == b.At && a.Action == b.Action && a.NPC == b.NPC &&
		a.FallbackCheckpoints == b.FallbackCheckpoints && slices.Equal(a.Checkpoints, b.Checkpoints)
}

func (w *World) runAssistDialogue(e *entity, task *playerAssistTask, step activities.Step, npc *entity, result *residentNPCResult) {
	w.face(e, npc)
	if task.plan.ID == foobaPlan && step.Target.Action == "exchange" && step.Target.Keyword != "" {
		w.exchangeTalk(e, npc, step.Target.Keyword)
	} else if step.Target.Action == "gate" && step.Target.Keyword != "" {
		w.warpmanTalk(e, npc, step.Target.Keyword)
	} else {
		w.talkNPC(e, npc)
	}
	for range 12 {
		win := e.window
		if e.fight != nil || result.refused != "" || win == nil || win.npc != npc.id {
			break
		}
		if button := activityReply(step, task.plan.Event, win); button != 0 {
			w.npcWindowReply(e.id, npc.id, win.seq, button, "")
		} else {
			break
		}
	}
}

func (w *World) answerPlayerAssistNPC(e *entity, task *playerAssistTask, step activities.Step, npc *entity) {
	task.answering = true
	result := e.captureResidentNPC()
	defer func() { task.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, task, step, npc, result)
	w.continueHeroRuuTrainingAfterRecruitment(e, task.plan, step)
	next, ok := w.nativeActivityStep(e, task.plan)
	progressed := e.fight != nil || w.nativeActivityComplete(e, task.plan) || ok && (next.Task != step.Task || !samePlayerAssistRoute(next.Target, step.Target))
	if progressed && result.refused == "" {
		if e.window != nil && e.window.npc == npc.id {
			w.dismissWindow(e)
		}
		task.retryAt = w.now().Add(700 * time.Millisecond)
		return
	}
	if win := e.window; win != nil {
		// Let the player read or handle a reply which is outside the reviewed task path.
		e.client.Send(&proto.NpcWindow{ID: win.npc, Seq: win.clientSeq(), Kind: win.kind, Text: win.text, Buttons: win.buttons})
		w.pausePlayerAssistTaskFor(e, assistReasonNPC, result.describe("请手动处理 NPC 对话后继续"))
		return
	}
	if e.fight != nil || w.nativeActivityComplete(e, task.plan) {
		return
	}
	if result.refused != "" || ok && next.Task == step.Task && samePlayerAssistRoute(next.Target, step.Target) {
		w.pausePlayerAssistTaskFor(e, assistReasonNPC, result.describe("NPC 对话结束，任务仍在同一步"))
		return
	}
	task.retryAt = w.now().Add(700 * time.Millisecond)
}

func countIntValue(values []int, value int) int {
	count := 0
	for _, got := range values {
		if got == value {
			count++
		}
	}
	return count
}

// assistTaskKind is the task's declared purpose. Helper fields can overlap:
// a capture task also carries a training destination to approach its target
// area, so diagnostics classify by this kind, not by which fields are set.
type assistTaskKind string

const (
	assistKindCapture  assistTaskKind = "capture"
	assistKindRebirth  assistTaskKind = "rebirth"
	assistKindCampaign assistTaskKind = "campaign"
	assistKindJourney  assistTaskKind = "journey"
	assistKindQuest    assistTaskKind = "quest"
	assistKindTraining assistTaskKind = "training"
)

// declaredAssistTaskKind picks one kind for a task ID. The most specific
// purpose wins when an ID matches several catalogues.
func declaredAssistTaskKind(capture, rebirth, campaign, journey, quest, training bool) assistTaskKind {
	switch {
	case capture:
		return assistKindCapture
	case rebirth:
		return assistKindRebirth
	case campaign:
		return assistKindCampaign
	case journey:
		return assistKindJourney
	case quest:
		return assistKindQuest
	case training:
		return assistKindTraining
	}
	return ""
}
