package data

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestAngelMissionCatalog(t *testing.T) {
	body, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("#任务\r\n2,100,4;81;!89,前往寻找邬莉叶,48 # 测试\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "mission.txt")
	if err := os.WriteFile(file, body, 0600); err != nil {
		t.Fatal(err)
	}
	missions, err := LoadAngelMissions(file)
	if err != nil {
		t.Fatal(err)
	}
	want := AngelMission{ID: 2, MinLevel: 100, Required: []int{4, 81}, Forbidden: []int{89}, Detail: "前往寻找邬莉叶", Limit: 48 * time.Hour}
	if len(missions) != 1 || !reflect.DeepEqual(missions[2], want) {
		t.Fatalf("got %+v, want %+v", missions, want)
	}
}

func TestReferenceAngelMissionCatalog(t *testing.T) {
	if os.Getenv("STONEAGE_MISSION_PACK") == "" {
		t.Skip("set the reference pack directory")
	}
	missions, err := LoadAngelMissions(filepath.Join(os.Getenv("STONEAGE_MISSION_PACK"), "mission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) != 4 {
		t.Fatalf("expected four quests from the reference pack, got %d", len(missions))
	}
	for id := 1; id <= 4; id++ {
		if m := missions[id]; m.MinLevel != 100 || m.Limit != 48*time.Hour ||
			len(m.Required) < 3 || len(m.Forbidden) != 0 || m.Required[0] != 4 || m.Required[1] != 81 {
			t.Errorf("invalid reference quest %d: %+v", id, m)
		}
	}
}
