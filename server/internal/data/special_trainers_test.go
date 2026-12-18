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
	old := g.Battle.Skills[639].Option
	g.Battle.Skills[639].Option = "changed"
	before := len(g.NPCs[4035])
	if n, err := g.RestoreSpecialTrainers(dir); err == nil || n != 0 || len(g.NPCs[4035]) != before || g.TrainingFloors[4035] != nil {
		t.Fatal("partial restore", n, err)
	}
	g.Battle.Skills[639].Option = old
	if n, err := g.RestoreSpecialTrainers(dir); err != nil || n != 5 {
		t.Fatal(n, err)
	}
	if n, err := g.RestoreSpecialTrainers(dir); err != nil || n != 0 {
		t.Fatal(n, err)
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
