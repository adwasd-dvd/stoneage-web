package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/world"
)

// Timing model for converting battles into time (see README in the PR):
// a round takes the command input plus the animation time the server
// allows per event (armTurnTimer: 1.5 s per event), scaled by battleSpeed;
// a battle adds its start and end transitions; a wild battle adds the
// expected walk between encounters; each recovery item used outside battle
// adds one item use.
const (
	inputSeconds      = 2.0
	eventSeconds      = 1.5
	transitionSeconds = 4.0
	itemUseSeconds    = 1.0
)

// Outcome is one simulated battle.
type Outcome struct {
	Win, Timeout      bool
	Rounds, Events    int
	PlayerDown        bool
	PetDown           bool
	MountFell         bool
	HealsInBattle     int
	HealsAfter        int
	XP                world.MetaSimXP
	Seconds           float64
	EnemyCount        int
	PetSkill          string
	PetName, Mount    string
	PlayerHP, PetHP   int
	PlayerMax, PetMax int
}

// Opp is a resolved opponent.
type Opp struct {
	Opponent
	area *data.EncountArea
	arg  string
	walk float64 // seconds of walking between two wild battles
}

type Sim struct {
	game *data.Game
	ms   *world.MetaSim
	rule world.Rules
	max  int
}

func newSim(game *data.Game, rules world.Rules, maxRounds int) *Sim {
	return &Sim{game: game, ms: world.NewMetaSim(game, rules, 1), rule: rules, max: maxRounds}
}

func (s *Sim) resolve(o Opponent) (*Opp, error) {
	out := &Opp{Opponent: o}
	switch o.Kind {
	case "area":
		for i := range s.game.Battle.Areas {
			if a := &s.game.Battle.Areas[i]; a.Index == o.Area {
				out.area = a
				break
			}
		}
		if out.area == nil {
			return nil, fmt.Errorf("opponent %s: no encounter area %d", o.ID, o.Area)
		}
		steps := s.ms.EncounterSteps(out.area)
		if steps <= 0 {
			// encounterRate 0 or an area whose encounter cap is 0: nobody meets these enemies.
			return nil, fmt.Errorf("opponent %s: area %d has no encounters under these rules", o.ID, o.Area)
		}
		out.walk = steps * s.ms.StepSeconds()
	case "npc":
		floors := make([]int, 0, len(s.game.NPCs))
		for f := range s.game.NPCs {
			floors = append(floors, f)
		}
		slices.Sort(floors)
		for _, f := range floors {
			for _, n := range s.game.NPCs[f] {
				if n.Function != "NPCEnemy" || out.arg != "" {
					continue
				}
				for _, a := range n.Args {
					if a == "file:"+o.File {
						out.arg = n.Arg
					}
				}
			}
		}
		if out.arg == "" {
			return nil, fmt.Errorf("opponent %s: no battle NPC with file:%s", o.ID, o.File)
		}
	default:
		return nil, fmt.Errorf("opponent %s: unknown kind %q", o.ID, o.Kind)
	}
	return out, nil
}

// seedFor fixes one run's random stream from the plan seed, the pair and the run number.
func seedFor(base uint64, build, opp string, run int) uint64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d|%s|%s|%d", base, build, opp, run)
	return h.Sum64()
}

// petSkillChoice is the index of the battle pet's skill slot to use, -1 for none.
type petSkillChoice int

// run simulates one battle under the fixed command policy.
func (s *Sim) run(seed uint64, build world.MetaSimBuild, heal Heal, opp *Opp, skill petSkillChoice) (Outcome, error) {
	var out Outcome
	s.ms.Reseed(seed)
	b := s.ms.NewBattle()
	m, err := s.ms.Join(b, build, 0)
	if err != nil {
		return out, err
	}
	var enemies []*battle.Fighter
	if opp.area != nil {
		enemies = s.ms.Encounter(opp.area)
	} else {
		enemies = s.ms.NPCEnemies(opp.arg)
	}
	if len(enemies) == 0 {
		return out, fmt.Errorf("opponent %s produced no enemies", opp.ID)
	}
	out.EnemyCount = len(enemies)
	for _, f := range enemies {
		b.Add(f)
		b.DuelPointBattle = b.DuelPointBattle || f.DuelPoints > 0
	}
	player, pet := m.Player(), m.BattlePet()
	out.PetName, out.Mount = m.PetName(), m.MountName()
	var petSkill *data.Skill
	if pet != nil && skill >= 0 && int(skill) < len(pet.Skills) {
		petSkill = pet.Skills[skill]
		if petSkill != nil {
			out.PetSkill = petSkill.Name
		}
	}
	healAmount := 0
	if heal.Item > 0 {
		if def := s.game.Items[heal.Item]; def != nil {
			_, healAmount = battle.ItemRecovery(def.Argument)
		}
	}
	surprise := 0
	if opp.area != nil { // battles with a WinFunc (battle NPCs) skip BATTLE_SurpriseCheck
		surprise = b.Surprise(player.Luck)
	}
	win := -1
	for round := 0; round < s.max; round++ {
		cmds := map[int]battle.Command{}
		if !(round == 0 && surprise == 2) {
			if !policy(b, m, heal, petSkill, &out.HealsInBattle, cmds) {
				break
			}
		}
		ev := b.Resolve(cmds)
		out.Rounds++
		out.Events += len(ev)
		if over, w := b.Over(); over {
			win = w
			break
		}
		if player.Escaped || player.Flown {
			win = 1
			break
		}
	}
	if win < 0 {
		out.Timeout = true
	}
	out.Win = win == 0
	out.PlayerDown = player.HP <= 0 || player.Flown
	out.PetDown = pet != nil && (pet.HP <= 0 || pet.Flown)
	out.MountFell = player.Ride != nil && player.Ride.Fell
	if out.Win {
		out.XP = m.Experience(win)
	}
	out.PlayerHP, out.PlayerMax = player.HP, player.MaxHP
	if pet != nil {
		out.PetHP, out.PetMax = pet.HP, pet.MaxHP
	}
	// Top up after the battle with the same item: the character, the battle
	// pet and a mount still ridden. A downed character is back at 1 HP.
	if healAmount > 0 {
		deficit := func(hp, maxHP int) int {
			if hp <= 0 {
				hp = 1
			}
			return int(math.Ceil(float64(max(0, maxHP-hp)) / float64(healAmount)))
		}
		out.HealsAfter = deficit(player.HP, player.MaxHP)
		if pet != nil {
			out.HealsAfter += deficit(pet.HP, pet.MaxHP)
		}
		if r := player.Ride; r != nil && !r.Fell {
			out.HealsAfter += deficit(r.HP, r.MaxHP)
		}
	}
	speed := s.rule.BattleSpeed
	if speed <= 0 {
		speed = 1
	}
	out.Seconds = transitionSeconds + float64(out.Rounds)*inputSeconds + float64(out.Events)*eventSeconds/speed +
		float64(out.HealsAfter)*itemUseSeconds + opp.walk
	return out, nil
}

func ratio(hp, maxHP int) float64 {
	if maxHP <= 0 {
		return 1
	}
	return float64(hp) / float64(maxHP)
}

// policy fills one member's commands for the round: heal the character or the
// battle pet below the thresholds, otherwise attack the weakest opponent; the
// pet uses its chosen skill. It reports false when no opponent is left.
func policy(b *battle.Battle, m *world.MetaSimMember, heal Heal, petSkill *data.Skill, heals *int, cmds map[int]battle.Command) bool {
	player, pet := m.Player(), m.BattlePet()
	target := lowestEnemy(b, 1-player.Side())
	if target < 0 {
		return false
	}
	cmds[player.Slot] = battle.Command{Kind: battle.Attack, Target: target}
	if heal.Item > 0 && (heal.MaxPerRun <= 0 || *heals < heal.MaxPerRun) {
		switch {
		case player.Alive() && ratio(player.HP, player.MaxHP) < heal.Self:
			if c, err := m.ItemCommand(heal.Item, player.Slot); err == nil {
				cmds[player.Slot] = c
				*heals++
			}
		case pet != nil && pet.Alive() && ratio(pet.HP, pet.MaxHP) < heal.Pet:
			if c, err := m.ItemCommand(heal.Item, pet.Slot); err == nil {
				cmds[player.Slot] = c
				*heals++
			}
		}
	}
	if pet != nil && pet.Alive() {
		cmds[pet.Slot] = petCommand(petSkill, pet, target)
	}
	return true
}

// lowestEnemy is the living fighter of a side with the least HP, as the residents' battle policy picks.
func lowestEnemy(b *battle.Battle, side int) int {
	target := -1
	for i := side * battle.SideOffset; i < (side+1)*battle.SideOffset; i++ {
		if f := b.F[i]; f.Alive() && (target < 0 || f.HP < b.F[target].HP) {
			target = i
		}
	}
	return target
}

// petCommand is BattlePetCommand's "W|skill|target": enemy-facing skills aim at
// the target, self and ally skills at the pet itself.
func petCommand(s *data.Skill, pet *battle.Fighter, target int) battle.Command {
	if s == nil || (s.Field != 0 && s.Field != 1) {
		return battle.Command{Kind: battle.None}
	}
	switch s.Target {
	case 0, 2, 5:
		target = pet.Slot
	}
	return battle.Command{Kind: battle.Attack, Target: target, Skill: s}
}
