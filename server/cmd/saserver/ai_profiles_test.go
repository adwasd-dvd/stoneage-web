package main

import (
	"context"
	"os"
	"testing"

	"sa/server/internal/data"
)

type catalogTestModel struct{}

func (catalogTestModel) Reply(context.Context, string, string) (string, error) {
	return "", nil
}

func TestEmbeddedAIProfilesMatchReleaseData(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set STONEAGE_TEST_DATA to the release data")
	}
	game, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := decodeAIProfiles(catalogTestModel{}, game, defaultAIProfiles)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 10 {
		t.Errorf("expected ten playable NPC profiles, got %d", len(profiles))
	}
}
