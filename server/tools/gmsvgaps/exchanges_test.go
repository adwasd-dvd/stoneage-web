package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"sa/server/internal/data"
)

func TestExchangeAudit(t *testing.T) {
	g := &data.Game{
		Items:  map[int]*data.ItemDef{0: {}, 1: {}},
		Battle: &data.BattleData{Enemies: map[int]*data.Enemy{4: {TempNo: 8}, 5: {TempNo: 9}}, Temps: map[int]*data.EnemyTemp{8: {}}},
		NPCs: map[int][]data.NPC{
			20: {{Function: "ExChangeMan", Arg: "GetItem:1*2,1*0,7,1*999,1*x,-1|GetPet:4*1,5,6"}},
			3:  {{Function: "Other", Arg: "GetPet:4"}, {Function: "ExChangeMan", Arg: "EventNo:10|TYPE:ACCEPT|GetRandItem:0,,1,1,1*2,|DelPet:PET>0-8*1,PET>0-8|EventEnd|EVENT:ITEM=1&PET>1-8,EVPET>1-8*2&ITEM=2|DelPet:EVDEL"}},
		},
	}
	var buf bytes.Buffer
	if err := auditExchanges(&buf, g); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	want := []string{
		"GetRandItem 0 1 0 1 ok", "GetRandItem 0 2 - - empty", "GetRandItem 0 3 1 1 ok", "GetRandItem 0 4 1 1 ok", "GetRandItem 0 5 - - invalid-item", "GetRandItem 0 6 - - empty",
		"DelPet 0 1 8 1 ok", "DelPet 0 2 8 all ok", "DelPet 1 2 8 all ok", "DelPet 2 1 8 2 ok",
		"GetItem 0 1 1 2 ok", "GetItem 0 2 1 - invalid-count", "GetItem 0 3 7 1 missing-item", "GetItem 0 4 1 - invalid-count", "GetItem 0 5 1 - invalid-count", "GetItem 0 6 - - invalid-item",
		"GetPet 0 1 4 1 atoi", "GetPet 0 2 5 1 missing-template", "GetPet 0 3 6 1 missing-enemy",
	}
	if len(lines) != len(want)+1 || !strings.HasPrefix(lines[1], "3\t2\t0\t0\t1\t\"10\"\t\"ACCEPT\"\t") || !strings.HasPrefix(lines[9], "3\t2\t0\t0\t2\t") {
		t.Fatal(buf.String())
	}
	for i, w := range want {
		f := strings.Split(lines[i+1], "\t")
		if len(f) != 14 || strings.Join(f[7:10], " ")+" "+strings.Join(f[11:], " ") != w {
			t.Errorf("row %d: %q; want %s", i+1, f, w)
		}
	}
	if err := auditExchanges(io.Discard, &data.Game{}); err == nil {
		t.Error("accepted empty pack")
	}
}
