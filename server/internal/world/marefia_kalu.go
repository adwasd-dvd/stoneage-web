package world

import "sa/server/internal/data"

const (
	jajaSoloFeather = 13063
	mmKaluWalk      = "s2-32c89d275b5a"
	mmKaluDirect    = "mm-kalu-direct"
	mmKaluViaJaja   = "mm-kalu-via-jaja"
	kaluAdvice      = "升到 30 级后去卡鲁它那（4000）。有单人羽毛 13064 可直达，或用 13063 到加加村后步行。" + kaluShopAdvice
)

func (w *World) kaluFeather(e *entity) (string, int) {
	if e.party != nil || noWarpFloors[e.floor] || residentHasFreight(e) || w.automaticWarpBlocked(e) {
		return "", -1
	}
	// Prefer the short route even if the Jaja feather is earlier in the bag.
	if i := w.marefiaSoloFeather(e, 13064, "0 4000 66 55"); i >= 0 {
		return mmKaluDirect, i
	}
	if i := w.jajaFeather(e); i >= 0 {
		return mmKaluViaJaja, i
	}
	return "", -1
}

func (w *World) jajaFeather(e *entity) int {
	return w.marefiaSoloFeather(e, jajaSoloFeather, "0 3000 94 97")
}

func (w *World) marefiaSoloFeather(e *entity, id int, arg string) int {
	return w.exactMarefiaFeather(e, id, arg)
}

func (w *World) exactMarefiaFeather(e *entity, id int, arg string) int {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		item := e.inv[i]
		if item == nil || item.ID != id || item.QuestReward || item.Merged {
			continue
		}
		if d := w.itemDef(item); d != nil && d.UseFunc == "ITEM_useWarp" && d.Argument == arg && d.Field != 1 {
			return i
		}
	}
	return -1
}

func (w *World) residentKaluLeg(e *entity, m *Pet) (*Pet, string) {
	if m.TempNo != transPetRebel || m.EnemyID != 1479 || !w.marefiaRouteReady(e, mmKaluWalk, 3000, 4000) {
		return nil, ""
	}
	// Both generations share the native 30-level dialogue. Do not spend
	// a ticket if the ordinary arrival could select a different spirit.
	for slot, other := range e.pets.Pets {
		if other != m && w.sceneryPetAvailable(e, slot, 30) {
			return nil, ""
		}
	}
	d := w.importedAssistRoutes[mmKaluWalk]
	if e.floor == 3000 || e.floor == 200 || e.floor == 4000 {
		if !w.residentScriptReadyWithSpace(e, d.program, 0) {
			return nil, ""
		}
		if e.floor != 3000 {
			if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); !ok {
				return nil, ""
			}
		}
		return m, mmKaluWalk
	}
	if e.floor != 5540 && e.floor != fishingVillage && e.floor != fishingElderHouse {
		return nil, ""
	}
	hp, mp := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 || e.char.MP >= 0 && e.char.MP*2 < mp || !w.residentBattlePetAvailable(e, e.pets.Battle) || w.petAt(e, e.pets.Battle) == m {
		return nil, ""
	}
	leg, _ := w.kaluFeather(e)
	if leg == mmKaluDirect && w.aiWalkable(4000, 66, 55) || leg == mmKaluViaJaja && w.aiWalkable(3000, 94, 97) {
		return m, leg
	}
	if q, ok := w.kaluOrder(e); ok && q.pet == m && !w.residentWorkBlocked(e, residentBid{Goal: "script", Script: mmKaluTransfer}) {
		r := e.aiActor.resident
		if r.lastScript != mmKaluTransfer || !w.now().Before(r.lastScriptUntil) {
			return m, mmKaluTransfer
		}
	}
	return nil, ""
}
