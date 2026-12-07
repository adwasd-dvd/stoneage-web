// Command gmsvcheck checks that the published GMSV regression tests actually
// ran and passed in the release candidate's Go test JSON stream.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

type testKey struct {
	pkg  string
	name string
}

const (
	battlePackage = "sa/server/internal/battle"
	worldPackage  = "sa/server/internal/world"
)

var required = []testKey{
	{battlePackage, "TestDefeatedEnemyLootUsesComboAndPetOwners"},
	{battlePackage, "TestEquipmentDamageAppliesPerMountedComboHit"},
	{worldPackage, "TestBattleDropsFollowAttacksAcrossNativeRescue"},
	{worldPackage, "TestEquipmentDamageLiveItemAndSocketing"},
	{worldPackage, "TestEquipmentExperienceSettlesOriginalItems"},
	{worldPackage, "TestFieldItemActionAndGroundBlocking"},
	{worldPackage, "TestJoinBattleWatchFallback"},
	{worldPackage, "TestNativeAccountItemDepot"},
	{worldPackage, "TestNativeAccountPetDepot"},
	{worldPackage, "TestNativeAttributeDrinks"},
	{worldPackage, "TestNativePetSealItems"},
	{worldPackage, "TestNativeWaterwayEventChangesWalkingAndStandingEncounters"},
	{worldPackage, "TestNativeZhuangDongDrinkReward"},
	{worldPackage, "TestPetExperienceStonePetDoesNotEarnBattleExperience"},
	{worldPackage, "TestPetExperienceStoneUsesNativeDataAndPersists"},
	{worldPackage, "TestPetFeedingFameUsesFinalLevelForEachGrowth"},
	{worldPackage, "TestWatchSelectionChecksFacingTileAndCapsChoices"},
}

func main() {
	pattern := flag.Bool("pattern", false, "print the go test -run pattern for the required cases")
	flag.Parse()
	if *pattern {
		names := make([]string, 0, len(required))
		for _, tc := range required {
			names = append(names, tc.name)
		}
		fmt.Printf("^(%s)$\n", strings.Join(names, "|"))
		return
	}
	if err := verify(os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Verified all %d required GMSV release tests.\n", len(required))
}

func verify(input io.Reader) error {
	dec := json.NewDecoder(input)
	passed := make(map[testKey]bool)
	packages := make(map[string]bool)
	for {
		var event struct {
			Action, Package, Test, ImportPath string
		}
		err := dec.Decode(&event)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read Go test events: %w", err)
		}
		switch event.Action {
		case "fail":
			return fmt.Errorf("Go test failed in %s %s", event.Package, event.Test)
		case "build-fail":
			return fmt.Errorf("Go package build failed in %s", event.ImportPath)
		case "pass":
			if event.Test == "" {
				packages[event.Package] = true
			} else {
				passed[testKey{event.Package, event.Test}] = true
			}
		}
	}

	var unverified []string
	for _, tc := range required {
		if !passed[tc] || !packages[tc.pkg] {
			unverified = append(unverified, tc.pkg+"/"+tc.name)
		}
	}
	if len(unverified) != 0 {
		return fmt.Errorf("missing passing GMSV release evidence:\n  %s", strings.Join(unverified, "\n  "))
	}
	return nil
}
