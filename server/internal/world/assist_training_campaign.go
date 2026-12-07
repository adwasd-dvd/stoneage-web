package world

const trainingCampaignID = "fishing-training-140"

func (w *World) trainingCampaignStop(e *entity) trainingTransportStop {
	var chosen trainingTransportStop
	for _, stop := range trainingTransportStops {
		if stop.level > e.char.Level {
			break
		}
		if landing, ok := w.trainingTransportLanding(stop); ok && w.trainingTransportBlock(e, landing) == "" {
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

func (w *World) trainingCampaignBlock(e *entity) string {
	if e.char.Level >= 140 {
		return "角色已经达到 140 级"
	}
	if e.party != nil {
		return "自动换区前请先离队；组队可由队长向传送员选点。"
	}
	if w.fishingTrainingTransport() == nil {
		return "此世界没有渔村练级传送员。"
	}
	if w.elderPos(e).Floor != fishingElderHouse {
		return "请在渔村村长家设置记录点，供升级后自动换区。"
	}
	if e.floor != fishingVillage && e.floor != fishingElderHouse && !w.trainingCampaignAtStop(e) {
		return "请从渔村、村长家或本线路的练级点开始。"
	}
	stop := w.trainingCampaignStop(e)
	if stop.floor == 0 || e.char.Level >= stop.level+22 {
		return "当前没有可用的适级练级点，请核对进度和练级地图。"
	}
	return ""
}
