package world

import (
	"strings"
	"testing"
)

func TestAirlineHandoffs(t *testing.T) {
	w := &World{}
	e := &entity{inv: &inventory{}, pets: &petBag{}, floor: 5000}
	check := func(script, contains string) {
		t.Helper()
		id, hint := w.airlineStep(e)
		if id != script || !strings.Contains(hint, contains) {
			t.Fatalf("want %s %s, got %s %s", script, contains, id, hint)
		}
	}
	e.pets.Pets[0] = &Pet{Level: 1, TempNo: 271, EventPet: true}
	check("s2-a56fc31e6126", "空位")
	e.pets.Pets[1] = &Pet{Level: 1, TempNo: 272, FreeName: "留着"}
	e.pets.Pets[3] = &Pet{Level: 2, TempNo: 274}
	e.char.Level = 81
	check("", "成人仪式")
	e.setEventDone(4)
	check(flightStop, "第 2、4 格")
	e.floor = 1100
	check("", "先回福村")
	if _, hint := w.airlineStep(e); strings.Contains(hint, "福村到乘机点") || !strings.Contains(hint, "第 2、4 格") {
		t.Fatalf("manual return must preserve the pet warning without naming a missing script: %s", hint)
	}
	e.floor = 6000
	e.char.Gold = 900
	check("", "差 100 石币")
	e.party = &party{}
	check("", "离队")
	e.party = nil
	e.floor = 5543
	check("s2-7c9967613968", "推荐函")
	e.inv[10] = &Item{ID: 19696}
	check("s2-c8386b321425", "入口")
	e.floor = 5577
	check("", "说明书")
	e.inv[10] = &Item{ID: 19697}
	check("", "寄存")
	e.setEventNow(81)
	check("s2-283d64a4835a", "金刚阵")
	e.floor = 5582
	check("s2-84e84d2df025", "老大")
	e.floor = 5580
	check("", "拿信")
	e.inv[10] = &Item{ID: 19698}
	check("s2-989cc32a8c74", "回航空公司")
	e.setEventDone(81)
	check("", "已完成")
	if e.char.Gold != 900 || e.pets.freeCount() != PetSlots-3 || e.inv[10].ID != 19698 {
		t.Fatal("hint changed inventory")
	}
}
func TestRedRexHandoffs(t *testing.T) {
	w := &World{}
	e := &entity{inv: &inventory{}, pets: &petBag{}, floor: 5511}
	check := func(script, contains string) {
		t.Helper()
		id, hint := w.redRexStep(e)
		if id != script || !strings.Contains(hint, contains) {
			t.Fatalf("want %s %s, got %s %s", script, contains, id, hint)
		}
	}
	check("quest:hero-island-rescue", "失踪")
	e.setEventDone(63)
	check("", "守护")
	e.inv[10] = &Item{ID: 18544}
	check("quest:hero-water-stone", "委托")
	e.setEventNow(64)
	check("s2-dff4ea3ecc0e", "公文")
	e.floor = 500
	check("quest:hero-water-stone", "通行证")
	e.setEventDone(65)
	check("", "补领")
	e.inv[11] = &Item{ID: 18553}
	check("s2-eb5a6bc1d187", "入场")
	e.floor = 5532
	check("s2-11a8c1c282ae", "钥匙")
	e.inv[10] = &Item{ID: 18562}
	check("quest:hero-fire-stone", "花费")
	e.floor = 5000
	check(flightStop, "单人")
	e.floor = 5543
	check("s2-3e6d2af1dcb6", "考古家")
	e.inv[10] = &Item{ID: 18558}
	check("", "已完成")
}
