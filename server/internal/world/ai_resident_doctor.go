package world

import (
	"crypto/sha256"
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const doctorQuest = "doctor-beluka"
const doctorCapture = "capture:191"
const doctorPayment = "PET>29-191*1"

// Only the capture started for Haru can nominate a recruit. Reloading a
// character cannot reconstruct this authority from a slot or a species.
func (w *World) bindDoctorCatch(e *entity, p *Pet) {
	if !isResident(e) || e.assistTask == nil || !e.eventNow(16) || !e.eventDone(15) || e.eventDone(16) {
		return
	}
	r := e.aiActor.resident
	if r.sharedAssist != nil && r.sharedAssist.task == e.assistTask && r.doctorPet == nil &&
		p.TempNo == 191 && p.Level == 1 && p.GetLevel == 1 && p.Owner == e.char.ID && p.CommissionID == 0 {
		r.doctorPet = p
		r.nextDoctor = time.Time{}
	}
}

func doctorRecruit(e *entity, p *Pet) bool {
	return p != nil && isResident(e) && e.aiActor.resident.doctorPet == p && e.eventNow(16) && e.eventDone(15) && !e.eventDone(16) &&
		p.TempNo == 191 && p.GetLevel == 1 && p.Owner == e.char.ID && p.FreeName == "" && p.HP > 0 && !p.Away && !p.Guard && p.CommissionID == 0 &&
		!p.EventPet && p.MailItem == nil && len(p.Items) == 0 && !p.AutoSwap && p.Trans == 0 && p.Fused == 0 && !p.incubating()
}

// ArgField is a substring lookup, even in dialogue. Pin the complete
// reviewed event15_1 for unattended requests and hand-ins. A changed
// script needs review before the resident may spend or surrender a pet.
func reviewedDoctor(n *entity) bool {
	return n != nil && n.npc != nil && fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) == "8fb8e3ba2c404be94fb2e6e59bc53ec7f91f9098d5f16217abb72472631314c6"
}

func (w *World) doctorNPC() *entity {
	n := w.residentActivityNPC(activities.Route{Floor: 11006, At: activities.Point{11, 11}, Action: "exchange", NPC: "sainasu/event/event15_1"})
	if !reviewedDoctor(n) {
		return nil
	}
	return n
}

func (w *World) residentDoctorChoice(e *entity) residentChoice {
	if (e.floor != 2000 && e.floor != 11006 && e.floor != 3300 && e.floor != 200 && !(e.floor == 1400 && e.eventNow(15) && !e.eventDone(15))) || e.eventDone(16) || e.char.Level < 30 {
		return residentChoice{}
	}
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" ||
		r.returning || r.prepTrip != nil || r.afterSupply != nil || r.script != nil || r.sharedAssist != nil ||
		e.assistTask != nil || e.party != nil || e.busy() || e.window != nil || w.now().Before(r.nextDoctor) ||
		w.fixedResidentReadyForRebirth(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: doctorQuest}) {
		return residentChoice{}
	}
	if r.doctorFirst != nil || r.doctorTraining != nil || r.doctorOut != nil {
		return residentChoice{}
	}
	if !e.eventDone(15) {
		return w.firstDoctorChoice(e)
	}
	if e.floor == 200 {
		if w.planDoctorTraining(e) != nil {
			return residentChoice{"quest", "带任务宠到阿布洞练到 30 级", 5.6}
		}
		return residentChoice{}
	}
	condition := parseExPet(doctorPayment)
	if e.floor == 3300 {
		if !e.eventNow(16) || r.doctorPet != nil || w.belowEncounterHP(e, 65) || e.char.Charm < 50 || w.Rules.EncounterRate <= 0 || !w.Rules.ShareExp {
			return residentChoice{}
		}
		// addPet fills the first vacancy. Never recruit for a hand-in
		// that would take an older eligible pet ahead of that vacancy.
		vacancy := e.pets.free()
		for i, p := range e.pets.Pets {
			if condition.match(p, "", false) && i < vacancy {
				return residentChoice{}
			}
		}
		spot, _, ok := w.playerCaptureDestination(doctorCapture)
		if !ok || w.playerCaptureBlock(e, spot) != "" {
			return residentChoice{}
		}
		return residentChoice{"quest", "为哈鲁捕捉一只 1 级贝鲁卡", 4.6}
	}
	if e.floor == 2000 {
		if w.doctorOutboundReady(e) {
			return residentChoice{"quest", "在渔村补票前往乌鲁力村", 4.6}
		}
		return residentChoice{}
	}
	n := w.doctorNPC()
	if n == nil || chebyshev(e, n) != 1 {
		return residentChoice{}
	}
	if !e.eventNow(16) {
		return residentChoice{"quest", "向哈鲁接取第二项恐龙研究委托", 4.4}
	}
	if w.doctorOutboundReady(e) {
		return residentChoice{"quest", "继续前往乌鲁力村捕捉贝鲁卡", 4.6}
	}
	for slot, p := range e.pets.Pets {
		if condition.match(p, "", false) {
			if doctorRecruit(e, p) && slot != e.pets.Battle && slot != e.pets.Ride && e.pets.Standby&(1<<slot) == 0 {
				return residentChoice{"quest", "向哈鲁交付本次养成的贝鲁卡", 5.5}
			}
			break
		}
	}
	return residentChoice{}
}

func (w *World) startResidentDoctor(e *entity) bool {
	choice := w.residentDoctorChoice(e)
	if choice.value == 0 {
		return false
	}
	r := e.aiActor.resident
	r.nextDoctor = w.now().Add(20 * time.Minute)
	if !e.eventDone(15) {
		return w.startFirstDoctor(e)
	}
	if e.floor == 200 {
		d := w.planDoctorTraining(e)
		slot := w.doctorFeather(e)
		if d == nil || slot < 0 {
			return false
		}
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if e.floor != 2000 {
			return false
		}
		r.doctorTraining = d
		e.aiActor.goal = "恐龙博士② · 阿布洞培养"
		return true
	}
	if e.floor == 3300 {
		if !w.startResidentSharedAssist(e, doctorCapture, "恐龙博士② · 捕捉贝鲁卡") {
			return false
		}
		r.sharedAssist.task.capture.doctor = true
		return true
	}
	if e.eventNow(16) && r.doctorPet == nil {
		r.doctorOut = &doctorOutbound{until: w.now().Add(time.Hour)}
		if e.floor == 2000 {
			r.doctorOut.leg = len(doctorExitTrail)
		}
		r.nextDoctor = time.Time{}
		return true
	}
	n := w.doctorNPC()
	result := e.captureResidentNPC()
	defer func() { e.window = nil; e.residentNPC = nil }()
	step := activities.Step{DialogueType: "request", DialogueEvent: 16, Target: activities.Route{Action: "exchange"}}
	submitting := e.eventNow(16)
	if submitting {
		result.doctor = n
		result.handIn = r.doctorPet
		step.DialogueType = "exchange"
	}
	w.talkNPC(e, n)
	for range 6 {
		win := e.window
		if result.refused != "" || win == nil || win.npc != n.id {
			break
		}
		button := activityReply(step, 16, win)
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if submitting && e.eventDone(16) {
		r.doctorPet = nil
	} else if submitting || !e.eventNow(16) {
		return false
	}
	r.nextDoctor = time.Time{}
	w.recordAIProfile(e.aiActor, "恐龙博士②", choice.reason)
	if !submitting && w.doctorOutboundReady(e) {
		r.doctorOut = &doctorOutbound{until: w.now().Add(time.Hour)}
	}
	return true
}

func (o exchangeOffer) matchesDoctor(e, n *entity, b string) bool {
	if e.residentNPC == nil || e.residentNPC.doctor == nil {
		return true
	}
	if !reviewedDoctor(n) || n != e.residentNPC.doctor || n.floor != 11006 || e.floor != 11006 || o.preview == "" {
		return false
	}
	if e.aiActor.resident.doctorFirst != nil {
		for key, want := range map[string]string{"EventNo": "15", "TYPE": "ACCEPT", "EVENT": "NOWEV=15&PET>14-74", "DelPet": "PET>14-74*1", "GetRandItem": doctorFirstPool, "EndSetFlg": "15"} {
			if v, ok := data.ArgField(b, key); !ok || v != want {
				return false
			}
		}
		return true
	}
	for key, want := range map[string]string{"EventNo": "16", "TYPE": "ACCEPT", "EVENT": "ENDEV=15&NOWEV=16&PET>29-191", "DelPet": doctorPayment, "GetPet": "95", "EndSetFlg": "16"} {
		if v, ok := data.ArgField(b, key); !ok || v != want {
			return false
		}
	}
	return true
}
