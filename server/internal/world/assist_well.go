package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
)

const (
	wellEntrance = "s2-a9a418f43ec5"
	wellInside   = wellEntrance + "-p27"
	wellRouteID  = "katan-well-merchant"
	wellReturnID = "katan-well-return"
)

// ⑦迷幻洞窟 lines 22–26 bridge the two imported walks. Only use the
// reviewed walks: in particular never promote a shop or a pause to a gate.
func (w *World) withWellRoute(programs []*activities.Script) []*activities.Script {
	var outside, inside *activities.Script
	for _, p := range programs {
		if p.ID == wellRouteID || slices.Contains(p.Aliases, wellRouteID) {
			return programs
		}
		switch p.ID {
		case wellEntrance:
			outside = p
		case wellInside:
			inside = p
		}
	}
	if outside == nil || inside == nil || outside.Unavailable != "" || inside.Unavailable != "" ||
		fmt.Sprintf("%x", experienceSourceVersion(outside)) != "4ff5687c851d87a8f4e30a1d3df094264d6269c4b324ee04e93fdbbaae905859" ||
		fmt.Sprintf("%x", experienceSourceVersion(inside)) != "5c6ba39e94ac751358ecf881f5a5aad1da0cefdd414b81304e69211069777d48" {
		return programs
	}
	p := &activities.Script{
		ID: wellRouteID, Title: "⑦迷幻洞窟 · 卡坦村经水井到商人", Category: "任务", Folder: "版本任务 › 1.82",
		Purpose: "仅带路，从卡坦村（74,102）出发，自动确认水井看守的免费通行，经过迷幻洞窟，到“欺骗”的商人旁停止。无需羽毛，买卖请手动操作。",
		Floor:   1400, Anchor: activities.Point{74, 102}, Entries: slices.Clone(outside.Entries),
		Contract: &activities.ScriptContract{Status: activities.ContractPending, Evidence: "脚本2 ⑦迷幻洞窟，水井看守免费入洞。"},
	}
	p.Contract.Requires = outside.Requirements()
	p.Contract.Requires.Gates = []string{"水井的看守：LV>0"}
	p.Contract.Produces.At = &activities.ContractPlace{Floor: 10408, Anchor: activities.Point{28, 25}}
	// The second walk begins with waitmap 10402, then walks from the
	// actual gate landing (25,19) to its first waypoint (21,21).
	p.Code = append(slices.Clone(outside.Code[:len(outside.Code)-1]), []string{"talk", "100", "97"}, []string{"button", "左键"})
	p.Code = append(p.Code, inside.Code...)
	route, err := w.compileScript2Route(p, nil)
	if err != nil || route.Destination.Floor != 10408 || route.Destination.At != p.Contract.Produces.At.Anchor || route.Destination.Encounter != 0 {
		return programs
	}
	programs = append(programs, p)
	return w.appendWellReturn(programs)
}

func (w *World) appendWellReturn(programs []*activities.Script) []*activities.Script {
	// The original walk ends at the counter. Keep the free exit optional
	// and independent of the island tour that also passes this floor.
	add := w.classicWalkBuilder(&programs, "迷幻洞窟 · ", "genout/10402d.create 商人层东南出口")
	add(wellReturnID, "从商人旁步行返回卡坦村", 10408, []classicWalkPoint{
		{28, 25, 0}, {32, 36, 0}, {39, 40, 0}, {42, 40, 1400}, {79, 73, 0},
	})
	return programs
}

// A standalone visit ends at the shop. An idle resident can then take
// the free exit. Never take over a tour, a shop window or an onward job.
func (w *World) leaveWellCounter(e *entity) bool {
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || r.script != nil || r.sharedAssist != nil || r.returning ||
		a.sparring || r.clinicVisited || r.afterSupply != nil || r.prepTrip != nil || w.residentTripCommitment(e) != "" ||
		e.floor != 10408 || e.x != 28 || e.y != 25 || e.busy() || e.party != nil || e.bus != nil || e.window != nil || e.assistTask != nil {
		return false
	}
	if _, stone := sotProgress(e); stone != 0 {
		return false
	}
	// Only follow the reviewed free walk, never an imported namesake.
	d := w.importedAssistRoutes[wellReturnID]
	expected := w.appendWellReturn(nil)
	if d.program == nil || len(expected) != 1 || experienceSourceVersion(d.program) != experienceSourceVersion(expected[0]) || !w.residentSharedAssistProgram(d.program) {
		return false
	}
	return w.startResidentSharedAssist(e, wellReturnID, d.program.Title)
}
