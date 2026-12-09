package activities

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

//go:embed script_commands.json
var scriptCommandData []byte

// Script is a program compiled for the native game action executor. Empty
// instructions preserve source offsets for relative jumps and failure reports.
type Script struct {
	ID, Title, Category string
	Purpose             string
	Unavailable         string   `json:"unavailable,omitempty"`
	StartFeather        int      `json:"start_feather,omitempty"`
	StartItem           string   `json:"start_item,omitempty"`
	RequiredItems       []int    `json:"required_items,omitempty"`
	AutoMinLevel        int      `json:"auto_min_level,omitempty"`
	RunMinutes          int      `json:"run_minutes,omitempty"`
	LegacyNotes         []string `json:"legacy_notes,omitempty"`
	Floor               int
	Anchor              Point
	Aliases             []string
	Entries             []ScriptEntry
	Code                [][]string
	SourceLines         []int           `json:"source_lines,omitempty"`
	Contract            *ScriptContract `json:"contract,omitempty"`
	labels              map[string]int
	offsets             map[int]int
}

// ScriptContract declares what a program needs, spends and yields so that
// programs can be chained (#530). Inferred contracts stay ContractPending
// until the program has been used and checked in the live world.
type ScriptContract struct {
	Status   string           `json:"status"`
	Evidence string           `json:"evidence,omitempty"`
	Requires ContractRequires `json:"requires"`
	Consumes ContractConsumes `json:"consumes"`
	Produces ContractProduces `json:"produces"`
}

// ContractPending marks an automatically inferred contract (待确认).
const ContractPending = "待确认"

type ContractPlace struct {
	Floor  int   `json:"floor"`
	Anchor Point `json:"anchor"`
}

type ContractRequires struct {
	At        *ContractPlace `json:"at,omitempty"`
	CharLevel int            `json:"charLevel,omitempty"`
	WildLevel [2]int         `json:"wildLevel,omitempty"` // enemy levels met on the way
	Items     []string       `json:"items,omitempty"`
	Gates     []string       `json:"gates,omitempty"` // NPCs that let the route pass on conditions
}

type ContractConsumes struct {
	Minutes int      `json:"minutes,omitempty"`
	Gold    int      `json:"gold,omitempty"`
	Items   []string `json:"items,omitempty"`
}

type ContractProduces struct {
	At    *ContractPlace `json:"at,omitempty"`
	Pets  []string       `json:"pets,omitempty"`
	Items []string       `json:"items,omitempty"`
}

type ScriptEntry struct {
	Floor  int
	Anchor Point
}

func LoadScripts(path string) ([]*Script, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file struct {
		Version  int
		Programs json.RawMessage
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	var programs []*Script
	switch file.Version {
	case 1:
		if err := json.Unmarshal(file.Programs, &programs); err != nil {
			return nil, err
		}
	case 2:
		programs, err = compileNativeScripts(file.Programs)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown script library version %d", file.Version)
	}
	known := make(map[string]string, len(programs))
	for _, program := range programs {
		if program == nil || program.ID == "" || len(program.Code) == 0 {
			return nil, fmt.Errorf("invalid script program")
		}
		for _, id := range append([]string{program.ID}, program.Aliases...) {
			if previous := known[id]; id == "" || previous != "" {
				return nil, fmt.Errorf("duplicate or empty script reference %q in %q and %q", id, previous, program.ID)
			}
			known[id] = program.ID
		}
		program.labels = make(map[string]int)
		for i, line := range program.Code {
			if len(line) == 2 && line[0] == "label" {
				program.labels[strings.ToLower(line[1])] = i
			}
		}
		if len(program.SourceLines) == len(program.Code) {
			program.offsets = make(map[int]int, len(program.Code))
			for pc, line := range program.SourceLines {
				if _, exists := program.offsets[line]; !exists {
					program.offsets[line] = pc
				}
			}
		}
	}
	return programs, nil
}

func compileNativeScripts(raw json.RawMessage) ([]*Script, error) {
	var registry struct {
		Commands, Settings map[string]string
	}
	if err := json.Unmarshal(scriptCommandData, &registry); err != nil {
		return nil, err
	}
	nativeToVM := make(map[string]string, len(registry.Commands))
	for vm, command := range registry.Commands {
		if command == "" || nativeToVM[command] != "" {
			return nil, fmt.Errorf("invalid or duplicate native command %q", command)
		}
		nativeToVM[command] = vm
	}
	settings := make(map[string]string, len(registry.Settings))
	for setting, command := range registry.Settings {
		if command == "" || nativeToVM[command] != "" || settings[command] != "" {
			return nil, fmt.Errorf("invalid or duplicate native setting %q", command)
		}
		settings[command] = setting
	}
	var wire []struct {
		*Script
		Steps [][]string
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, err
	}
	programs := make([]*Script, 0, len(wire))
	for _, program := range wire {
		if program.Script == nil || len(program.Steps) == 0 || len(program.Code) != 0 {
			return nil, fmt.Errorf("invalid native script: expected steps and metadata")
		}
		for i, instruction := range program.Steps {
			if len(instruction) == 0 {
				continue
			}
			op, ok := nativeToVM[instruction[0]]
			if !ok {
				setting, mapped := settings[instruction[0]]
				if !mapped {
					return nil, fmt.Errorf("native script %q step %d: unknown action %q", program.ID, i+1, instruction[0])
				}
				program.Steps[i] = append([]string{"set", setting}, instruction[1:]...)
				continue
			}
			instruction[0] = op
		}
		program.Code = program.Steps
		programs = append(programs, program.Script)
	}
	return programs, nil
}

func (s *Script) Jump(pc int, target string) (int, bool) {
	target = strings.TrimSpace(strings.TrimPrefix(target, "goto "))
	if strings.HasPrefix(target, "+") || strings.HasPrefix(target, "-") {
		if offset, err := strconv.Atoi(target); err == nil {
			if s.offsets != nil {
				to, ok := s.offsets[s.Line(pc)+offset]
				return to, ok
			}
			to := pc + offset
			return to, to >= 0 && to < len(s.Code)
		}
	}
	to, ok := s.labels[strings.ToLower(target)]
	return to, ok
}

func (s *Script) Line(pc int) int {
	if s.offsets != nil && pc >= 0 && pc < len(s.SourceLines) {
		return s.SourceLines[pc]
	}
	return pc + 1
}
