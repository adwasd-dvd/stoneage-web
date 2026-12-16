package world

import (
	"os"
	"testing"
	"time"
)

func TestAirlineFishWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{airlineFishSam: 10201, airlineFishKuo: 10201, airlineFishQika: 200}, false, 200*time.Millisecond)
}
