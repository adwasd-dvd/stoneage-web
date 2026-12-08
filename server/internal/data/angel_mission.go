package data

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const AngelMissionLimit = 100 // MAXMISSION

type AngelMission struct {
	ID        int
	MinLevel  int
	Required  []int
	Forbidden []int
	Detail    string
	Limit     time.Duration
}

// LoadAngelMissions reads the five fields consumed by GMSV's LoadMissionList.
func LoadAngelMissions(path string) (map[int]AngelMission, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	missions := make(map[int]AngelMission)
	scanner := bufio.NewScanner(bytes.NewReader(b))
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line, _, _ := strings.Cut(GBK(scanner.Bytes()), "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) != 5 {
			return nil, fmt.Errorf("mission.txt line %d: expected 5 fields", lineNo)
		}
		id, idErr := strconv.Atoi(strings.TrimSpace(fields[0]))
		level, levelErr := strconv.Atoi(strings.TrimSpace(fields[1]))
		hours, hoursErr := strconv.Atoi(strings.TrimSpace(fields[4]))
		if idErr != nil || id <= 0 || id >= AngelMissionLimit || levelErr != nil || level <= 0 ||
			hoursErr != nil || hours <= 0 || int64(hours) > int64((1<<63-1)/time.Hour) ||
			strings.TrimSpace(fields[3]) == "" {
			return nil, fmt.Errorf("mission.txt line %d: invalid mission definition", lineNo)
		}
		if _, exists := missions[id]; exists {
			return nil, fmt.Errorf("mission.txt line %d: duplicate mission %d", lineNo, id)
		}
		mission := AngelMission{ID: id, MinLevel: level, Detail: strings.TrimSpace(fields[3]), Limit: time.Duration(hours) * time.Hour}
		for _, field := range strings.Split(fields[2], ";") {
			field = strings.TrimSpace(field)
			if field == "" {
				continue
			}
			value, forbidden := strings.CutPrefix(field, "!")
			flag, err := strconv.Atoi(value)
			if err != nil || flag < 0 || flag >= 1024 {
				return nil, fmt.Errorf("mission.txt line %d: invalid event flag %q", lineNo, field)
			}
			if forbidden {
				mission.Forbidden = append(mission.Forbidden, flag)
			} else {
				mission.Required = append(mission.Required, flag)
			}
		}
		missions[id] = mission
	}
	return missions, scanner.Err()
}

// ApplyAngelMissionData uses the reference task list and restores the original
// reward exchange NPC when it is absent from the shipped data.
func (g *Game) ApplyAngelMissionData(dir string) error {
	missions := g.AngelMissions
	if missions == nil {
		var err error
		missions, err = LoadAngelMissions(filepath.Join(dir, "mission.txt"))
		if err != nil {
			return err
		}
	}
	const placement = "sa75/angel/angel.create"
	const rewardArg = "file:sa75/angel/angelitem"
	npcDir := filepath.Join(dir, "npc")
	b, err := os.ReadFile(filepath.Join(npcDir, filepath.FromSlash(placement)))
	if err != nil {
		return err
	}
	for _, n := range parseCreate(GBK(b), placement) {
		if n.Type != "changeevent" || !slices.Contains(n.Args, rewardArg) {
			continue
		}
		f := g.Floors[n.Floor]
		if f == nil || !f.In(n.X, n.Y) || n.Sprite <= 0 {
			return fmt.Errorf("精灵召唤领奖 NPC 坐标或图号无效")
		}
		n.Function, n.Arg = "ExChangeMan", argString(npcDir, n.Args)
		if n.Arg == "" {
			return fmt.Errorf("精灵召唤领奖 NPC 参数缺失")
		}
		if !slices.ContainsFunc(g.NPCs[n.Floor], func(placed NPC) bool {
			return placed.X == n.X && placed.Y == n.Y && placed.Name == n.Name
		}) {
			g.NPCs[n.Floor] = append(g.NPCs[n.Floor], n)
		}
		g.AngelMissions = missions
		return nil
	}
	return fmt.Errorf("参考包缺少精灵召唤领奖 NPC")
}
