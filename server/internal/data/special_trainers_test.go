package data

import (
	"os"
	"testing"
)

func TestSpecialTrainerOverlay(t *testing.T) {
	base, dir := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || dir == "" {
		t.Skip("needs both game packs")
	}
	g, err := Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(dir); err != nil {
		t.Fatal(err)
	}
	// A mismatch at the last shop must not leave earlier shops installed.
	old := g.Battle.Skills[833].Option
	g.Battle.Skills[833].Option = "changed"
	before := len(g.NPCs[4035])
	if n, err := g.RestoreSpecialTrainers(dir); err == nil || n != 0 || len(g.NPCs[4035]) != before || g.TrainingFloors[4035] != nil {
		t.Fatal("partial restore", n, err)
	}
	g.Battle.Skills[833].Option = old
	if n, err := g.RestoreSpecialTrainers(dir); err != nil || n != 5 {
		t.Fatal(n, err)
	}
	if n, err := g.RestoreSpecialTrainers(dir); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	for floor, want := range map[int]string{5103: "615,616,617,618,631,635,636,831", 4000: "543,583,830,625,627,629,632,637,639,832,833"} {
		got := ""
		for _, n := range g.NPCs[floor] {
			if n.IsSpecialTrainer() {
				got, _ = ArgField(n.Arg, "pet_skill")
			}
		}
		if got != want {
			t.Error(floor, got, want)
		}
	}
	for _, id := range []int{614, 638, 640, 641} {
		for _, floor := range []int{4000, 5103} {
			if g.SpecialTrainingSkill(floor, id) != nil {
				t.Error(floor, id)
			}
		}
	}
	if g.PetTrainingCode(5103, 1132) != "" {
		t.Error("species mismatch")
	}
}

func TestFishingVillageLesson(t *testing.T) {
	base, dir := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || dir == "" {
		t.Skip("needs both game packs")
	}
	g, err := Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(dir); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{1132, 1280} {
		if got := g.PetTrainingCode(2000, id); got != "" {
			t.Errorf("unrelated pet %d received training codes %q", id, got)
		}
	}
	if g.PetTrainingCode(2000, 1133) == "" || g.PetTrainingCode(2000, 1047) == "" || g.PetTrainingCode(2000, 725) == "" {
		t.Fatal("valid species lost")
	}
	s := g.SpecialTrainingSkill(2000, 830)
	if s == nil || s.ID != 830 || s.Option != "3|5" || s.Price != 2000 || s.TrainingCode != "Pa" {
		t.Errorf("missing village lesson %+v", s)
	}
	if g.Battle.Skills[614].Option != "6|8" || g.SpecialTrainingSkill(2000, 614) != nil {
		t.Error("changed existing skill or offered wrong one")
	}
	for _, id := range []int{650, 651, 652, 831, 832, 833} {
		if g.SpecialTrainingSkill(2000, id) != nil {
			t.Errorf("unrelated offer %d", id)
		}
	}
}
