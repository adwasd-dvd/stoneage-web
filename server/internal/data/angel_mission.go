package data

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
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
