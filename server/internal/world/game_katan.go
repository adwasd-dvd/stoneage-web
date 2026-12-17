package world

import (
	"fmt"
	"sa/server/internal/data"
	"strings"
)

// Only the two fish exchanges before completion of seimu/event/event02_1.
// Later dinosaur exchanges can reuse the receipt. Event 81 asks for dragons.
type KatanFishFact struct {
	Stage        int    `json:"stage"`
	Pet          string `json:"pet"`
	Template     int    `json:"template"`
	Floor        int    `json:"floor"`
	X            int    `json:"x"`
	Y            int    `json:"y"`
	MinLevel     int    `json:"minLevel"`
	MaxLevel     int    `json:"maxLevel"`
	DeliverLevel int    `json:"deliverLevel"`
}

func KatanFishReferences() []KatanFishFact {
	rows := make([]KatanFishFact, 0, 4)
	for stage := 1; stage <= 2; stage++ {
		for _, route := range []string{airlineFishSam, airlineFishQika} {
			j, ok := katanSite(route, stage == 2)
			if !ok {
				return nil
			}
			rows = append(rows, KatanFishFact{stage, j.pet, j.temp, j.floor, j.x, j.y, j.low, j.high, 25})
		}
	}
	return rows
}

func katanPublicGuide(q string) (residentGuideExcerpt, bool) {
	note := residentGuideExcerpt{Title: "卡坦委托 · 捉鱼"}
	switch q {
	case "卡坦捉鱼", "卡坦怎么交鱼", "金飞捉鱼", "金飞任务之捉鱼", "卡坦捕获证明":
		note.Text = "先在地图100找移动的卡坦接委托。先交加格和邦恩吉，凭证2607放背包，再交加克拉和克邦凯斯。各要恰好25级的普通宠，改名也会被选中。航空公司另收飞龙。"
	default:
		if !strings.HasPrefix(q, "卡坦") {
			return residentGuideExcerpt{}, false
		}
		for _, f := range KatanFishReferences() {
			if q == "卡坦"+f.Pet+"在哪抓" || q == "卡坦"+f.Pet+"在哪" {
				note.Text = fmt.Sprintf("第%d批的%s可在地图%d（%d,%d）遇到，野生%d–%d级。要练到恰好%d级，停战休息，交付前核对宠物格位。", f.Stage, f.Pet, f.Floor, f.X, f.Y, f.MinLevel, f.MaxLevel, f.DeliverLevel)
				break
			}
		}
	}
	return note, note.Text != ""
}

// Private catalog hint only. It grants no permission to deliver or select pets.
func (w *World) katanFishHint(e *entity) string {
	if e.eventDone(35) {
		return "卡坦捉鱼已完成。后续委托也可能使用同号凭证，请另向卡坦核对。"
	}
	if !e.eventNow(35) {
		return "先在地图100找移动的卡坦接捉鱼委托。金飞航空公司另收飞龙。"
	}
	second := w.exItemCheck(e, 2607, exEq)
	var notes []string
	count := 0
	for i, it := range e.inv {
		if it == nil || it.ID != 2607 {
			continue
		}
		count += it.count()
		if i < data.EquipSlots || count > 1 {
			notes = append(notes, "捕获证明2607已装备或有多件。请先核对，交付时同号凭证可能一并收走。")
			break
		}
	}
	if second {
		notes = append(notes, "第二批，交付还会收走背包凭证2607。")
	} else {
		notes = append(notes, "背包没有凭证2607，按第一批核对。已交过请先查寄放。")
	}
	for _, f := range KatanFishReferences() {
		if (f.Stage == 2) != second {
			continue
		}
		cond := exPetCond{temp: f.Template, flg: exEq, level: f.DeliverLevel}
		var slots []string
		for i, p := range e.pets.Pets {
			if p == nil || p.TempNo != f.Template {
				continue
			}
			label := fmt.Sprintf("第%d格", i+1)
			switch {
			case p.EventPet:
				label += "任务宠不符"
			case cond.match(p, "", false):
				label += "25级匹配"
			case p.Level > f.DeliverLevel:
				label += "超过25级"
			default:
				label += fmt.Sprintf("%d级待练", p.Level)
			}
			if i == e.pets.Battle || i == e.pets.Ride {
				label += "（战骑中）"
			}
			slots = append(slots, label)
		}
		if len(slots) == 0 {
			slots = append(slots, "未随身携带")
		}
		notes = append(notes, f.Pet+"："+strings.Join(slots, "、")+"。")
	}
	return strings.Join(notes, "") + "只收恰好25级的普通宠，同种按格位先后选，改名不保护。先寄放想保留的宠物，核对后手动交付。"
}
