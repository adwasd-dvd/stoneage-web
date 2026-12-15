package main

import (
	"bytes"
	"encoding/csv"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/data"
)

func TestManualDefinitions(t *testing.T) {
	b := &data.BattleData{Magics: map[int]*data.Magic{11: {}}}
	for _, tc := range []struct {
		sk          *data.Skill
		want, draws string
	}{
		{nil, "missing-skill", ""},
		{&data.Skill{Func: "PETSKILL_Intensify"}, "unregistered", ""},
		{&data.Skill{Func: "PETSKILL_Combined", Option: "综合法|3|11|12|11|13"}, "partial-pool", "2/3"},
		{&data.Skill{Func: "PETSKILL_Combined", Option: "综合法|1|12|11"}, "empty-pool", "0/1"},
		{&data.Skill{Func: "PETSKILL_Combined", Option: "综合法|1|11"}, "check-effect", "1/1"},
	} {
		if got, n := manualDefinition(b, tc.sk); got != tc.want || n != tc.draws {
			t.Errorf("%+v got %s %s", tc, got, n)
		}
	}
}

func TestManualsCompareTrainingSources(t *testing.T) {
	sk := &data.Skill{ID: 712, Name: "a\tb", Func: "PETSKILL_SetMagicPet", TrainingCode: "Hj"}
	skills := map[int]*data.Skill{712: sk, 9: {ID: 9}}
	train := &data.PetTraining{Codes: map[int]string{1: "Hj&", 2: "AaHj", 3: "Hj", 4: "Hj"}, Skills: skills}
	g := &data.Game{
		Items: map[int]*data.ItemDef{
			7:  {UseFunc: "ITEM_useSkillCanned", Argument: "712"},
			4:  {UseFunc: "ITEM_useSkillCanned", Argument: "9"},
			10: {UseFunc: "ITEM_useSkillCanned", Argument: "712x"},
			6:  {UseFunc: "ITEM_useRecovery"},
		},
		Battle: &data.BattleData{Skills: skills, Temps: map[int]*data.EnemyTemp{
			1: {Name: "A", Slot: 1, Skills: [7]int{712}},
			2: {Name: "B", Slot: 1, Skills: [7]int{9, 712}},
			3: {Name: "C", Slot: 0, Skills: [7]int{712}},
		}},
		FishingMarket:  &data.FishingMarket{Training: train},
		TrainingFloors: map[int]*data.PetTraining{7405: {Codes: map[int]string{}, Skills: skills}, 1234: {}},
	}
	alt := *sk
	alt.TrainingCode = "different"
	var out, summary bytes.Buffer
	if err := writeManuals(&out, &summary, g, nil, map[int]*data.Skill{712: &alt}, map[int]string{1: "A", 2: "X"}); err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(&out)
	r.Comma = '\t'
	rows, err := r.ReadAll()
	if err != nil || len(rows) != 4 || !strings.Contains(summary.String(), "manuals=3") {
		t.Fatalf("%v %s %s", err, out.String(), summary.String())
	}
	if rows[1][0] != "4" || rows[1][12] != "no-code-required" || rows[3][6] != "missing-skill" {
		t.Fatal(rows)
	}
	v := rows[2]
	if v[4] != sk.Name || v[8] != "different-training" || !slices.Equal(v[11:17], []string{"1", "no-table", "2", "1", "no-skill", "0"}) {
		t.Fatal(v)
	}
}

func TestManualShopFloors(t *testing.T) {
	g := &data.Game{
		Battle: &data.BattleData{Skills: map[int]*data.Skill{1: {}, 2: {Unlisted: true}, 3: {}}},
		NPCs: map[int][]data.NPC{
			300: {{Function: "PetSkillShop", Arg: "main_msg:hello|pet_skill:1,1,2,8"}},
			120: {{Function: "PetSkillShop", Arg: "main_msg:hello|pet_skill:1"}, {Function: "NPC_FreePetSkill", Arg: "main_msg:hi|pet_skill:1,2,3"}},
			210: {{Function: "NPC_FreePetSkill", Arg: "pet_skill:1"}},
		},
		TrainingFloors: map[int]*data.PetTraining{120: {Skills: map[int]*data.Skill{1: {}, 2: {Unlisted: true}}}},
	}
	a, b := manualShopFloors(g, false), manualShopFloors(g, true)
	if len(a) != 1 || a[1] != "120,300" || len(b) != 1 || b[1] != "120" {
		t.Fatal(a, b)
	}
}

func TestManualsRejectEmptyCatalog(t *testing.T) {
	var out bytes.Buffer
	items := map[int]*data.ItemDef{1: {}}
	for _, g := range []*data.Game{{Items: items}, {}} {
		ref := items
		if len(g.Items) > 0 {
			ref = nil
		}
		if err := auditManuals(&out, &out, g, ref, ""); err == nil || !strings.Contains(err.Error(), "incomplete item") || out.Len() != 0 {
			t.Fatalf("%v %s", err, out.String())
		}
	}
}
