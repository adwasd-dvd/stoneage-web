package world

import (
	"fmt"
	"strings"

	"sa/server/internal/proto"
)

const (
	rideQuerySeq  = 1023 // FreeRideQuery window type, internal to the server
	rideQueryRows = 14   // drawWideWindow fits 17 lines including the heading and hints.
)

// RideQuery is the field button equivalent of C220. Only the requesting
// character's current equipment, licences, family and carried pets are read.
func (w *World) RideQuery(charID int) {
	w.Do(func() {
		if e := w.players[charID]; e != nil {
			w.showRideQuery(e, 0)
		}
	})
}

func (w *World) showRideQuery(e *entity, page int) {
	if e.busy() || e.pets == nil {
		return
	}
	rows := w.rideRoster
	if len(rows) == 0 {
		w.sysMsg(e, "暂无骑宠资料。", colorYellow)
		return
	}
	pages := (len(rows) + rideQueryRows - 1) / rideQueryRows
	if page < 0 || page >= pages {
		return
	}
	buttons := BtnOK
	if page > 0 {
		buttons |= BtnPrev
	}
	if page+1 < pages {
		buttons |= BtnNext
	}
	var b strings.Builder
	fmt.Fprintf(&b, "骑宠查询    第 %d/%d 页    共 %d 种\n", page+1, pages, len(rows))
	b.WriteString("重新上骑的资格按人物、骑乘书、庄园和装备判断。\n")
	b.WriteString("随身宠物还需满足等级、忠诚等条件，详见宠物栏。")
	for i := page * rideQueryRows; i < min((page+1)*rideQueryRows, len(rows)); i++ {
		sprite, name := rows[i].Sprite, rows[i].Name
		// Same mountSprite decision as rideRequirements (including resident
		// mount selection) and the trainer. It does not require owning the pet.
		status := "无资格"
		if w.mountSprite(e, sprite) != 0 {
			status = "有资格"
		}
		carried := ""
		for j, p := range e.pets.Pets {
			if p == nil || p.Away || p.Egg != nil || w.petSprite(p) != sprite {
				continue
			}
			carried = "  随身"
			if j == e.pets.Ride {
				carried = "  骑乘中"
				if status == "无资格" {
					status = "下骑后不可重骑"
				}
				break
			}
		}
		fmt.Fprintf(&b, "\n%d  %s%s  %s", sprite, status, carried, name)
	}
	seq := w.nextWindowSeq()
	e.window = &npcWindow{seq: rideQuerySeq, wireSeq: seq, kind: "widemessage", buttons: buttons, ridePage: page}
	e.client.Send(&proto.NpcWindow{Seq: seq, Kind: "widemessage", Buttons: buttons, Text: b.String()})
}
