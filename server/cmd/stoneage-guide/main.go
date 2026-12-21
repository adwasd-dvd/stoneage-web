// Command stoneage-guide prints public reference excerpts without starting a world.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"sa/server/internal/data"
	"sa/server/internal/world"
)

func query(args []string, getenv func(string) string, out io.Writer) error {
	if len(args) > 0 && args[0] == "--catalog" {
		if len(args) == 2 && args[1] == "journeys" {
			return json.NewEncoder(out).Encode(struct {
				Schema  string              `json:"schema"`
				Records []world.JourneyFact `json:"records"`
			}{"stoneage.journeys.v1", world.JourneyReferences()})
		}
		if len(args) == 2 && args[1] == "stones" {
			return json.NewEncoder(out).Encode(struct {
				Schema  string                   `json:"schema"`
				Records []world.MarefiaStoneFact `json:"records"`
				Advice  string                   `json:"socketAdvice"`
			}{"stoneage.stones.v1", world.MarefiaStoneReferences(), world.MarefiaSocketAdvice})
		}
		if len(args) == 3 && args[1] == "marefia" && args[2] != "" {
			records := world.MarefiaReferences(data.LoadPetTalk(filepath.Join(args[2], "npc")))
			if len(records) == 0 {
				return fmt.Errorf("游戏数据目录中没有 MM 解限资料")
			}
			return json.NewEncoder(out).Encode(struct {
				Schema  string              `json:"schema"`
				Records []world.MarefiaFact `json:"records"`
			}{"stoneage.marefia.v1", records})
		}
		if len(args) == 2 && args[1] == "dark-cave" {
			return json.NewEncoder(out).Encode(struct {
				Schema  string               `json:"schema"`
				Records []world.DarkCaveFact `json:"records"`
			}{"stoneage.dark-cave.v1", world.DarkCaveReferences()})
		}
		if len(args) == 2 && args[1] == "growth" {
			return json.NewEncoder(out).Encode(struct {
				Schema        string                 `json:"schema"`
				GrowthAliases []world.PetGrowthAlias `json:"growthAliases"`
				Records       []world.PetGrowthFact  `json:"records"`
			}{"stoneage.growth.v1", world.PetGrowthAliases(), world.PetGrowthReferences()})
		}
		if len(args) == 2 && args[1] == "katan" {
			return json.NewEncoder(out).Encode(struct {
				Schema  string                `json:"schema"`
				Records []world.KatanFishFact `json:"records"`
			}{"stoneage.katan.v1", world.KatanFishReferences()})
		}
		if len(args) == 2 && args[1] == "jot" {
			return json.NewEncoder(out).Encode(struct {
				Schema  string              `json:"schema"`
				Records []world.JOTStopFact `json:"records"`
			}{"stoneage.jot.v1", world.JOTReferences()})
		}
		if len(args) == 2 && args[1] == "brothers" {
			records := world.BrothersReferences()
			if len(records) == 0 {
				return fmt.Errorf("五兄弟兑换资料不完整")
			}
			return json.NewEncoder(out).Encode(struct {
				Schema  string               `json:"schema"`
				Choose  int                  `json:"choose"`
				Records []world.BrothersFact `json:"records"`
			}{"stoneage.brothers.v1", 1, records})
		}
		if len(args) == 2 && args[1] == "storage" {
			return json.NewEncoder(out).Encode(struct {
				Schema  string              `json:"schema"`
				Records []world.StorageFact `json:"records"`
			}{"stoneage.storage.v1", world.StorageReferences()})
		}
		if len(args) == 2 && args[1] == "sot" {
			return json.NewEncoder(out).Encode(struct {
				Schema  string                 `json:"schema"`
				Records []world.IslandStopFact `json:"records"`
			}{"stoneage.sot.v1", world.IslandReferences()})
		}
		if len(args) == 2 && args[1] == "materials" {
			return json.NewEncoder(out).Encode(struct {
				Schema  string               `json:"schema"`
				Records []world.MaterialFact `json:"records"`
			}{"stoneage.materials.v1", world.MaterialReferences()})
		}
		if len(args) != 2 || args[1] != "travel" {
			return fmt.Errorf("用法：stoneage-guide --catalog travel|materials|sot|storage|brothers|jot|katan|growth|dark-cave|stones|journeys|marefia <游戏数据目录>")
		}
		return json.NewEncoder(out).Encode(struct {
			Schema  string             `json:"schema"`
			Records []world.TravelFact `json:"records"`
		}{"stoneage.travel.v1", world.TravelReferences()})
	}
	direct := len(args) > 0 && args[0] == "--answer"
	if direct {
		args = args[1:]
	}
	question := strings.TrimSpace(strings.Join(args, " "))
	if question == "" {
		return fmt.Errorf("用法：stoneage-guide [--answer] '游戏问题'")
	}
	var brain world.AIActorBrain
	if root := getenv("STONEAGE_GUIDE_DATA"); root != "" {
		brain.LoadMaterialQuestion(root, getenv("STONEAGE_GUIDE_REFERENCE"), question)
		if world.NeedsMarefiaGuide(question) && brain.LoadMarefiaGuide(data.LoadPetTalk(filepath.Join(root, "npc"))) == 0 {
			return fmt.Errorf("STONEAGE_GUIDE_DATA 中没有 MM 解限资料")
		}
	}
	sources := []string{"本版内置攻略"}
	for i, key := range []string{"STONEAGE_AI_RESIDENT_GUIDE", "STONEAGE_AI_RESIDENT_SCRIPT_GUIDE"} {
		if path := getenv(key); path != "" {
			if err := brain.LoadResidentGuide(path, i == 1); err != nil {
				return fmt.Errorf("%s 加载失败：%w", key, err)
			}
			sources = append(sources, []string{"玩家资料库", "旧版脚本攻略"}[i])
		}
	}
	hits := brain.QueryGuide(question)
	if direct {
		if len(hits) == 0 {
			_, err := fmt.Fprintln(out, "本服公开攻略未命中，请核实后再操作。")
			return err
		}
		for _, hit := range hits {
			for _, part := range hit.AnswerParts() {
				if _, err := fmt.Fprintf(out, "【%s · %s】\n%s\n", part.Section, part.Source, part.Excerpt); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return json.NewEncoder(out).Encode(struct {
		Sources []string         `json:"sources"`
		Hits    []world.GuideHit `json:"hits"`
	}{sources, hits})
}

func main() {
	if err := query(os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
