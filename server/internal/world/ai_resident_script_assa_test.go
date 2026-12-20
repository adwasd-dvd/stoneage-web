package world

import (
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Exercise actual line execution, including variable substitution and the
// relative jump. The entry script deliberately differs from the active frame.
func TestResidentScriptASSAConditions(t *testing.T) {
	w := &World{game: &data.Game{Items: map[int]*data.ItemDef{1: {Name: "飞行羽毛", UseFunc: "ITEM_useWarp", Argument: "0 5000 5 5"}}}}
	e := &entity{inv: &inventory{}, pets: &petBag{}}
	bag := e.inv[data.EquipSlots:]
	bag[3] = &Item{Name: "晒干的鱼", Pile: 3}
	bag[14] = &Item{ID: 1}
	bag[15] = &Item{Name: "晒干的鱼", Pile: 11}
	bag[44] = &Item{Name: "石头"}
	e.inv[data.SlotDeco2] = &Item{Name: "太阳神的首饰"}
	e.pets.Pets[3] = &Pet{Name: "乌力"}
	branch := func(id, command string, jump bool) {
		t.Helper()
		line := append(strings.Split(command, ","), "+2")
		program := &activities.Script{ID: id, Code: [][]string{line, {"pause"}, {"end"}}}
		run := &residentScriptRun{residentScriptFrame: residentScriptFrame{script: program}, entryID: "s2-parent", vars: map[string]string{"@fish": "晒干的鱼"}}
		if id == "s2-child" {
			run.entryID = "assa-parent"
		}
		want := 1
		if jump {
			want = 2
		}
		if stopped := w.executeResidentScriptLine(e, run, line[0], line[1:]); stopped || run.pc != want || run.acted {
			t.Errorf("%s %s stopped=%t pc=%d acted=%t, want pc=%d", id, command, stopped, run.pc, run.acted, want)
		}
	}
	branch("assa-child", "ifitem,4-5,=,@fish", false)
	branch("assa-child", "ifitem,4-5,!=,@fish", false)
	branch("assa-child", "ifitem,2-3,=,@fish", false)
	branch("assa-child", "ifitem,2-3,=,空位", true)
	branch("assa-child", "ifitem,4-5,=,空位", false)
	branch("assa-child", "ifitem,?,=,空位", true)
	branch("assa-child", "ifitem,?,!=,@fish", false)
	branch("assa-child", "ifitem,15,=,feather:5000", true)
	branch("assa-child", "ifitem,?,=,feather:5000", true)
	branch("assa-child", "ifitem,?,=,石头", false)
	branch("assa-child", "ifitem,空位,=,13", true)
	branch("assa-child", "check,道具,?,LIKE,*太阳神*", false)
	branch("assa-child", "check,道具,*,LIKE,*太阳神*", true)
	branch("assa-child", "ifitem,105,=,太阳神的首饰", true)
	branch("assa-child", "ifpet,4-5,=,乌力", false)
	branch("assa-child", "check,宠物,2-5,=,空位", false)
	branch("assa-child", "check,宠物,1-5,!=,乌力", false)
	branch("assa-child", "check,宠物,1-5,!=,水", true)
	branch("assa-child", "ifpet,空位,=,4", true)
	branch("assa-child", "ifpet,?,=,乌力", true)
	branch("assa-child", "ifpet,*,=,空位", true)
	branch("s2-child", "ifitem,104-105,LIKE,*太阳神*", true)
	branch("s2-child", "ifitem,4-5,=,@fish", true)
	branch("s2-child", "ifitem,?,=,石头", true)
	branch("s2-child", "ifitem,空位,=,41", true)

	bag[4] = &Item{Name: "晒干的鱼", Pile: 4}
	e.pets.Pets[4] = &Pet{Name: "乌力"}
	branch("assa-child", "ifitem,4-5,=,@fish", true)
	branch("assa-child", "check,道具,4|5,LIKE,*鱼", true)
	branch("assa-child", "check,道具,4-5|6,LIKE,*鱼", false)
	branch("assa-child", "ifitem,@fish,=,2", true)
	branch("assa-child", "check,道具,*晒干的鱼,=,7", true)
	branch("assa-child", "check,道具,*4,=,3", true)
	branch("assa-child", "check,道具,*15,=,1", true)
	branch("assa-child", "check,道具,*3,=,0", true)
	branch("assa-child", "ifpet,4-5,=,乌力", true)
	branch("assa-child", "check,宠物,4-5,LIKE,乌?", true)
	branch("assa-child", "ifpet,乌力,=,2", true)
	for i := range bag[:15] {
		if bag[i] == nil {
			bag[i] = &Item{Name: "石头"}
		}
	}
	branch("assa-child", "ifitem,?,=,空位", false)
	branch("assa-child", "check,道具,空位,=,0", true)
	branch("s2-child", "ifitem,空位,>,0", true)
}

func TestResidentScriptASSAInvalidSelectors(t *testing.T) {
	w := &World{}
	e := &entity{inv: &inventory{}, pets: &petBag{}}
	run := &residentScriptRun{}
	run.script = &activities.Script{ID: "assa-invalid"}
	for _, command := range []string{
		"ifitem,0,=,空位", "ifitem,16,=,空位", "ifitem,15-16,=,空位",
		"ifitem,110,!=,鱼", "ifitem,5-4,!=,鱼", "ifitem,4|,=,空位", "ifitem,4|16,=,鱼",
		"ifitem,9223372036854775807,=,空位", "ifitem,18446744073709551616,=,空位",
		"ifitem,@unknown,=,0", "ifpet,6,=,空位", "check,宠物,1-6,!=,乌力",
		"check,道具,*16,=,0", "check,道具,*4-5,=,0", "check,道具,?,LIKE,[",
	} {
		line := append(strings.Split(command, ","), "+2")
		if match, _, ok := w.residentScriptCondition(e, run, line[0], line[1:]); ok || match {
			t.Errorf("%s: match=%t valid=%t", command, match, ok)
		}
	}
}
