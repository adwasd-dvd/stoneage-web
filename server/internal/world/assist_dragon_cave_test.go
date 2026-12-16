package world

import (
	"os"
	"testing"
	"time"
)

func TestDragonCaveWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"dragon-flute": 20801, "dragon-speed": 20804, "dragon-power": 20805, "dragon-armor": 20806, "dragon-gate": 20807, "dragon-elder": 20807, "dragon-robe": 20807, "dragon-mail": 20807, dragonSpear: 20807}, false, 200*time.Millisecond)
}
