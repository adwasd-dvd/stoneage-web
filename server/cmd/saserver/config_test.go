package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestBattleGoldConfiguration(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		want int
	}{
		{"", 0},
		{"rules:\n  battleGold: 0\n", 0},
		{"rules:\n  battleGold: 100\n", 100},
		{"rules:\n  battleGold: -10\n", 0},
		{"rules:\n  battleGold: 42\n", 42},
		{"rules:\n  battleGold: 101\n", 100},
	} {
		cfg := defaultConfig()
		if err := yaml.Unmarshal([]byte(tc.yaml), &cfg); err != nil {
			t.Fatal(err)
		}
		r, err := cfg.Rules.world()
		if err != nil || r.BattleGold != tc.want {
			t.Errorf("rules %q: battleGold = %d, want %d, err = %v", tc.yaml, r.BattleGold, tc.want, err)
		}
	}
}

func TestEquipmentExperienceConfiguration(t *testing.T) {
	cfg := defaultConfig()
	if cfg.Rules.EquipmentExpRate != 0 {
		t.Fatal("equipment experience should default to the original zero configuration")
	}
	if err := yaml.Unmarshal([]byte("rules:\n  equipmentExpRate: 3\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	rules, err := cfg.Rules.world()
	if err != nil || rules.EquipmentExpRate != 3 {
		t.Fatalf("experience multiplier not mapped: %d, %v", rules.EquipmentExpRate, err)
	}
	cfg.Rules.EquipmentExpRate = -1
	if _, err := cfg.Rules.world(); err == nil {
		t.Fatal("negative equipment experience multiplier accepted")
	}
}

// config.local.yaml 只写 rules 的一两项时，其余的项目要保留原来的值。
func TestRulesPartialOverride(t *testing.T) {
	cfg := defaultConfig()
	if err := yaml.Unmarshal([]byte("rules:\n  expRate: 2.5\n  shareExp: false\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.Rules.world()
	if err != nil {
		t.Fatal(err)
	}
	if r.ExpRate != 2.5 || r.ShareExp || r.TurnTime != 30*time.Second || r.GroundGold != 1800*time.Second || r.FamilyFee != 10000 {
		t.Errorf("盖掉两项后的规则不对：%+v", r)
	}
	cfg.Rules.TurnTime = 1
	if _, err := cfg.Rules.world(); err == nil {
		t.Error("turnTime 1 秒应该不行")
	}
}

func TestTransportStepConfiguration(t *testing.T) {
	cfg := defaultConfig()
	r, err := cfg.Rules.world()
	if err != nil || r.BusStep != 200*time.Millisecond || r.AirplaneStep != 100*time.Millisecond {
		t.Fatalf("default transport steps: %s, %s, %v", r.BusStep, r.AirplaneStep, err)
	}
	if err := yaml.Unmarshal([]byte("rules:\n  busStep: 275\n  airplaneStep: 135\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err = cfg.Rules.world()
	if err != nil || r.BusStep != 275*time.Millisecond || r.AirplaneStep != 135*time.Millisecond {
		t.Fatalf("overridden transport steps: %s, %s, %v", r.BusStep, r.AirplaneStep, err)
	}
	cfg.Rules.AirplaneStep = 99
	if _, err := cfg.Rules.world(); err == nil {
		t.Fatal("expected invalid airplane step to be rejected")
	}
}

func TestProfessionDataConfiguration(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	write := func(file, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("config.yaml", "professionData: reference\n")
	cfg, _, err := loadConfig()
	if err != nil || cfg.ProfessionData != filepath.Join(root, "reference") || len(cfg.Warnings) != 0 {
		t.Fatalf("relative profession path was not loaded: %q, %v, %v", cfg.ProfessionData, cfg.Warnings, err)
	}
	override := filepath.Join(root, "override")
	write("config.local.yaml", "professionData: "+override+"\n")
	cfg, _, err = loadConfig()
	if err != nil || cfg.ProfessionData != override {
		t.Fatalf("local configuration did not override profession data: %q, %v", cfg.ProfessionData, err)
	}
	write("config.local.yaml", "professionData: \"\"\n")
	cfg, _, err = loadConfig()
	if err != nil || cfg.ProfessionData != "" {
		t.Fatalf("local configuration could not disable the reference pack: %q, %v", cfg.ProfessionData, err)
	}
}

func TestWatchOnlyConfiguration(t *testing.T) {
	cfg := defaultConfig()
	if cfg.Rules.WatchOnly || len(cfg.Rules.WatchOnlyFloors) != 0 {
		t.Fatal("watch-only overrides should default to off")
	}
	if err := yaml.Unmarshal([]byte("rules:\n  watchOnly: true\n  watchOnlyFloors: [124, 125]\n  noHelpFloors: [201]\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.Rules.world()
	if err != nil || !r.WatchOnly || len(r.WatchOnlyFloors) != 2 || r.WatchOnlyFloors[0] != 124 || r.WatchOnlyFloors[1] != 125 || len(r.NoHelpFloors) != 1 || r.NoHelpFloors[0] != 201 {
		t.Fatalf("watch-only configuration not applied: %+v, %v", r, err)
	}
}

func TestCancelAngelTransConfiguration(t *testing.T) {
	cfg := defaultConfig()
	r, err := cfg.Rules.world()
	if err != nil || r.CancelAngelTrans != 0 {
		t.Fatalf("default requires the hero mission: %d, %v", r.CancelAngelTrans, err)
	}
	if err := yaml.Unmarshal([]byte("rules:\n  cancelAngelTrans: 1\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err = cfg.Rules.world()
	if err != nil || r.CancelAngelTrans != 1 {
		t.Fatalf("CANCELANGLETRANS override was not carried into the world: %d, %v", r.CancelAngelTrans, err)
	}
}
