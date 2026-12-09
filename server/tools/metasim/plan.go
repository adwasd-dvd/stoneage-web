package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"sa/server/internal/world"
)

// Plan is the simulator input: bands, candidate builds and opponents.
// Builds and opponents are matched by band; every build of a band fights
// every opponent of that band.
type Plan struct {
	Seed      uint64     `json:"seed"`
	Runs      int        `json:"runs"`
	Pilot     int        `json:"pilot"` // runs per pet skill when choosing the pet's skill, 0 for 30
	MaxRounds int        `json:"max_rounds"`
	Bands     []Band     `json:"bands"`
	Builds    []Build    `json:"builds"`
	Opponents []Opponent `json:"opponents"`
	Duels     []Duel     `json:"duels,omitempty"`
}

type Band struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
	Trans int    `json:"trans,omitempty"`
}

// Build is a character loadout. Stats is a direction (STR, VIT, AGI, BAL) or
// Points gives the four allocations (vit, str, tgh, dex) explicitly.
type Build struct {
	ID       string   `json:"id"`
	Band     string   `json:"band"`
	Stats    string   `json:"stats"`
	Points   *[4]int  `json:"points,omitempty"`
	Element  [4]int   `json:"element"` // earth, water, fire, wind points (sum 10)
	Equip    []int    `json:"equip"`
	Pet      *PetSpec `json:"pet,omitempty"`
	Mount    *PetSpec `json:"mount,omitempty"`
	Heal     Heal     `json:"heal"`
	Loadout  string   `json:"loadout"`             // label shared by builds with the same pets and gear
	PetSkill string   `json:"pet_skill,omitempty"` // fixed battle-pet skill by name; empty lets a pilot choose in PvE
	Source   string   `json:"source"`              // acquisition path, free text
	Cost     int      `json:"cost"`                // estimated acquisition cost in gold, free text in Source
}

type PetSpec struct {
	Enemy  int    `json:"enemy"`
	Level  int    `json:"level,omitempty"` // 0 means the band level
	From   int    `json:"from,omitempty"`  // level when obtained (capture level), 0 for a level-1 pet
	Learn  []int  `json:"learn,omitempty"` // pet skills learned afterwards (petskill ids)
	Name   string `json:"name"`
	Grade  string `json:"grade,omitempty"`
	Source string `json:"source,omitempty"`
}

// Heal is the recovery item and the HP ratios below which the policy uses it.
type Heal struct {
	Item      int     `json:"item"`
	Self      float64 `json:"self"` // heal the character below this HP ratio
	Pet       float64 `json:"pet"`  // heal the battle pet below this HP ratio
	MaxPerRun int     `json:"max_per_run"`
}

// Opponent is a leveling spot (encounter area index) or a battle NPC (its file: argument).
type Opponent struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Bands []string `json:"bands"`
	Kind  string   `json:"kind"` // "area" or "npc"
	Area  int      `json:"area,omitempty"`
	File  string   `json:"file,omitempty"`
}

func loadPlan(path string) (*Plan, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if p.Runs <= 0 {
		p.Runs = 200
	}
	if p.Pilot <= 0 {
		p.Pilot = 30
	}
	if p.MaxRounds <= 0 {
		p.MaxRounds = 60
	}
	return &p, nil
}

// validate checks what both entries (runPlan and runDuels) rely on: unique
// band, build and opponent ids, and duels that name known bands and builds.
func (p *Plan) validate() error {
	seen := map[string]bool{}
	for _, b := range p.Bands {
		if seen["band|"+b.Name] {
			return fmt.Errorf("band %s is defined twice", b.Name)
		}
		seen["band|"+b.Name] = true
	}
	for _, b := range p.Builds {
		if seen["build|"+b.ID] {
			return fmt.Errorf("build id %s is defined twice", b.ID)
		}
		seen["build|"+b.ID] = true
	}
	for _, o := range p.Opponents {
		if seen["opp|"+o.ID] {
			return fmt.Errorf("opponent id %s is defined twice", o.ID)
		}
		seen["opp|"+o.ID] = true
	}
	for _, d := range p.Duels {
		if !seen["band|"+d.Band] {
			return fmt.Errorf("duel: unknown band %s", d.Band)
		}
		in := map[string]bool{}
		for _, id := range d.Builds {
			if !seen["build|"+id] {
				return fmt.Errorf("duel: unknown build %s", id)
			}
			if in[id] {
				return fmt.Errorf("duel in %s lists build %s twice", d.Band, id)
			}
			in[id] = true
		}
	}
	return nil
}

func (p *Plan) band(name string) (Band, bool) {
	for _, b := range p.Bands {
		if b.Name == name {
			return b, true
		}
	}
	return Band{}, false
}

// statPoints is the allocated points of a direction at a level: 20 points at
// creation plus levelUpPoints per level after the first.
func statPoints(dir string, level, perLevel int) ([4]int, error) {
	total := 20 + perLevel*(level-1)
	share := map[string][4]int{ // vit, str, tgh, dex in quarters
		"STR":      {1, 3, 0, 0},
		"VIT":      {3, 1, 0, 0},
		"AGI":      {0, 1, 0, 3},
		"BAL":      {1, 1, 1, 1},
		"PURE_STR": {0, 4, 0, 0},
		"PURE_AGI": {0, 0, 0, 4},
		"AGI_STR":  {0, 2, 0, 2},
		"AGI_DEF":  {0, 0, 2, 2},
		"AGI_VIT":  {2, 0, 0, 2},
		"STR_DEF":  {0, 2, 2, 0},
		"STR_VIT":  {2, 2, 0, 0},
	}
	q, ok := share[strings.ToUpper(dir)]
	if !ok {
		return [4]int{}, fmt.Errorf("unknown stat direction %q", dir)
	}
	var out [4]int
	used := 0
	for i, n := range q {
		out[i] = total * n / 4
		used += out[i]
	}
	for i := 0; used < total; i = (i + 1) % 4 { // hand the remainder to the leading stats
		if q[i] > 0 {
			out[i]++
			used++
		}
	}
	return out, nil
}

func (b Build) simBuild(band Band, rules world.Rules) (world.MetaSimBuild, error) {
	var pts [4]int
	if b.Points != nil {
		pts = *b.Points
	} else {
		var err error
		if pts, err = statPoints(b.Stats, band.Level, rules.LevelUpPoints); err != nil {
			return world.MetaSimBuild{}, err
		}
	}
	out := world.MetaSimBuild{Level: band.Level, Trans: band.Trans, Vital: pts[0], Str: pts[1], Tgh: pts[2], Dex: pts[3],
		Earth: b.Element[0], Water: b.Element[1], Fire: b.Element[2], Wind: b.Element[3], Equip: b.Equip}
	pet := func(s *PetSpec) *world.MetaSimPet {
		if s == nil {
			return nil
		}
		lv := s.Level
		if lv <= 0 {
			lv = band.Level
		}
		return &world.MetaSimPet{EnemyID: s.Enemy, Level: max(lv, s.From), From: s.From, Learn: s.Learn}
	}
	out.Pet, out.Mount = pet(b.Pet), pet(b.Mount)
	return out, nil
}
