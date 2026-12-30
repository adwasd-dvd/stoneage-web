package world

const trainingCampaignID = "fishing-training-140"

func (w *World) trainingCampaignStop(e *entity, d residentTrainingDestination) trainingTransportStop {
	level := w.trainingLevel(e, d)
	var chosen trainingTransportStop
	for i, stop := range trainingTransportStops {
		// Stops are ordered by difficulty. Skipping just the last one
		// would send a second retreat straight back to a harder area.
		if task := e.assistTask; d.stage == 0 && task != nil && task.training != nil {
			t := task.training
			if t.avoid == stop.encounter && t.avoidLevel == level && w.now().Before(t.avoidUntil) {
				break
			}
		}
		if d.stage != 0 && d.stage != i+1 || isResident(e) && d.stage == 0 && level > stop.level+32 {
			continue
		}
		if stop.level > level {
			break
		}
		if landing, ok := w.trainingTransportLanding(stop); ok && w.trainingTransportBlock(e, landing) == "" {
			if isResident(e) && !w.residentTrainingSpotSafe(e, w.trainingTransportArea(landing)) {
				continue
			}
			if isResident(e) && !d.petPair && chosen.floor != 0 {
				gap := min(12, level/3)
				// Retiring a low-yield zone sooner matters late in the curve.
				if level >= 110 {
					gap = 7
				}
				mob := w.residentAreaMonsterLevel(e, w.trainingTransportArea(landing))
				// When the previous area has fallen below half yield, prefer
				// an unlocked, safe stop close to our own level. Do not jump
				// to a much stronger group just to retire a slow route.
				maxGap, minYield := 18, 5
				if level >= 114 && mob <= level+8 {
					maxGap, minYield = 12, 50
				}
				if mob > level-gap && w.residentTrainingAreaFitsWithin(e, w.trainingTransportArea(chosen), maxGap, minYield) {
					continue
				}
			}
			chosen = landing
		}
	}
	return chosen
}

func (w *World) trainingCampaignAtStop(e *entity) bool {
	if w.game.Battle == nil {
		return false
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil {
		return false
	}
	for _, stop := range trainingTransportStops {
		if stop.floor == e.floor && stop.encounter == area.Index {
			return true
		}
	}
	return false
}

func (w *World) trainingCampaignPlan(e *entity, d residentTrainingDestination) (trainingTransportStop, string) {
	level := w.trainingLevel(e, d)
	if d.petPair {
		if why := w.trainingPairBlock(e, d.campaignFact().Until, d.trio); why != "" {
			return trainingTransportStop{}, why
		}
		if d.trio && level >= MaxLevel {
			return trainingTransportStop{}, "人物与双宠均已满级"
		}
		if level >= MaxLevel {
			return trainingTransportStop{}, "两只宠物已满级"
		}
	}
	if d.goals != nil && level >= MaxLevel {
		return trainingTransportStop{}, "所选对象均已达到目标等级"
	}
	if level >= 140 {
		return trainingTransportStop{}, "角色已经达到 140 级"
	}
	if e.party != nil {
		return trainingTransportStop{}, "自动换区前请先离队；组队可由队长向传送员选点。"
	}
	if w.fishingTrainingTransport() == nil {
		return trainingTransportStop{}, "此世界没有渔村练级传送员。"
	}
	trioTrip := d.trioVillageTrip()
	visitor := !trioTrip && d.stage == 0 && w.trainingOrigin(e) != 0
	selfPractice := d.selfChosenResidentPractice(e)
	if selfPractice {
		village := practiceRecordVillage(w.elderPos(e).Floor)
		if village == 0 {
			return trainingTransportStop{}, "当前记录点不支持这条渔村自选练级返程。"
		}
		visitor = village != fishingVillage
	} else if !trioTrip && !visitor && (d.goals == nil || isResident(e)) && w.elderPos(e).Floor != fishingElderHouse {
		return trainingTransportStop{}, "请在渔村村长家设置记录点，供升级后自动换区。"
	}
	if !w.trainingBase(e) && !w.trainingCampaignAtStop(e) && !(trioTrip && trioVillageAt(e.floor) != 0) {
		gate := selfPractice && e.floor == fishingOutskirts && e.assistTask != nil && e.assistTask.training != nil &&
			e.assistTask.training.destination.goals == d.goals && e.assistTask.training.gate
		if visitor && (gate || w.atTrainingOrigin(e)) {
			return trainingTransportStop{}, ""
		}
		return trainingTransportStop{}, "请从渔村、村长家或本线路的练级点开始。"
	}
	if d.stage > 0 {
		fact := d.campaignFact()
		if level < fact.Level || level >= fact.Until {
			return trainingTransportStop{}, "当前等级不在本段范围，请选择对应等级或全自动。"
		}
		stop, ok := w.trainingTransportLanding(trainingTransportStops[d.stage-1])
		if !ok {
			return trainingTransportStop{}, "练级点不可用"
		}
		if why := w.trainingTransportBlock(e, stop); why != "" {
			return trainingTransportStop{}, why
		}
	}
	stop := w.trainingCampaignStop(e, d)
	if stop.floor == 0 || level >= stop.level+22 && (!isResident(e) || !w.trainingYieldAtLevel(e, w.trainingTransportArea(stop), level, 20, 1, 2)) {
		return trainingTransportStop{}, noTrainingSpot
	}
	return stop, ""
}
