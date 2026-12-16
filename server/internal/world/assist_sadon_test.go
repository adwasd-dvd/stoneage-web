package world

import (
	"os"
	"testing"
	"time"
)

func TestSadonWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"sadon-elder": 1112, "sadon-first": 10701, "sadon-marina": 10701, "sadon-third": 10703, sadonGuard: 10703, "sadon-fifth": 10705, sadonMia: 10705, "sadon-return": 1112}, false, 200*time.Millisecond)
}
