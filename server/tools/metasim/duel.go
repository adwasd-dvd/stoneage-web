package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"sync"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/world"
)

// Duel is a round robin among builds of one band under the server's PvP
// rules (startDuel): character and battle pet against character and battle pet.
type Duel struct {
	Band   string   `json:"band"`
	Builds []string `json:"builds"`
	Runs   int      `json:"runs"` // per pairing, sides alternate; 0 uses the plan's runs
}

// DuelOutcome is one duel; Winner is 0 or 1 for the side, -1 for a draw at the round cap.
type DuelOutcome struct {
	Winner, Rounds int
}

// skillByName is the battle pet's skill slot with this name, or its first
// usable skill when the name is empty or missing.
func skillByName(pet *battle.Fighter, name string) *data.Skill {
	if pet == nil {
		return nil
	}
	var first *data.Skill
	for _, s := range pet.Skills {
		if s == nil || s.Field != 0 && s.Field != 1 {
			continue
		}
		if name != "" && s.Name == name {
			return s
		}
		if first == nil {
			first = s
		}
	}
	return first
}

func (s *Sim) duel(seed uint64, a, b Build, sa, sb world.MetaSimBuild) (DuelOutcome, error) {
	out := DuelOutcome{Winner: -1}
	s.ms.Reseed(seed)
	bt := s.ms.NewDuel()
	ma, err := s.ms.Join(bt, sa, 0)
	if err != nil {
		return out, err
	}
	mb, err := s.ms.Join(bt, sb, battle.SideOffset)
	if err != nil {
		return out, err
	}
	skA, skB := skillByName(ma.BattlePet(), a.PetSkill), skillByName(mb.BattlePet(), b.PetSkill)
	var healsA, healsB int
	for round := 0; round < s.max; round++ {
		cmds := map[int]battle.Command{}
		policy(bt, ma, a.Heal, skA, &healsA, cmds)
		policy(bt, mb, b.Heal, skB, &healsB, cmds)
		bt.Resolve(cmds)
		out.Rounds++
		if over, w := bt.Over(); over {
			out.Winner = w
			break
		}
	}
	return out, nil
}

type duelPair struct {
	band   string
	a, b   Build
	sa, sb world.MetaSimBuild
	runs   int
}

func runDuels(game *data.Game, rules world.Rules, plan *Plan, workers int, w io.Writer) error {
	if err := plan.validate(); err != nil {
		return err
	}
	byID := map[string]Build{}
	for _, b := range plan.Builds {
		byID[b.ID] = b
	}
	var pairs []duelPair
	for _, d := range plan.Duels {
		band, ok := plan.band(d.Band)
		if !ok {
			return fmt.Errorf("duel: unknown band %s", d.Band)
		}
		runs := d.Runs
		if runs <= 0 {
			runs = plan.Runs
		}
		sims := map[string]world.MetaSimBuild{}
		for _, id := range d.Builds {
			b, ok := byID[id]
			if !ok {
				return fmt.Errorf("duel: unknown build %s", id)
			}
			sb, err := b.simBuild(band, rules)
			if err != nil {
				return fmt.Errorf("duel build %s: %w", id, err)
			}
			sims[id] = sb
		}
		for i, x := range d.Builds {
			for _, y := range d.Builds[i+1:] {
				pairs = append(pairs, duelPair{band: d.Band, a: byID[x], b: byID[y], sa: sims[x], sb: sims[y], runs: runs})
			}
		}
	}
	type result struct{ aWins, bWins, draws, rounds int }
	results := make([]result, len(pairs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for k := 0; k < workers; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sim := newSim(game, rules, plan.MaxRounds)
			for j := range jobs {
				p := pairs[j]
				var r result
				for run := 0; run < p.runs; run++ {
					seed := seedFor(plan.Seed, "duel|"+p.a.ID, p.b.ID, run)
					var o DuelOutcome
					var err error
					aSide := run % 2 // sides alternate so neither build keeps the slot-order tie break
					if aSide == 0 {
						o, err = sim.duel(seed, p.a, p.b, p.sa, p.sb)
					} else {
						o, err = sim.duel(seed, p.b, p.a, p.sb, p.sa)
					}
					if err != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = fmt.Errorf("%s vs %s: %w", p.a.ID, p.b.ID, err)
						}
						mu.Unlock()
						break
					}
					r.rounds += o.Rounds
					switch o.Winner {
					case -1:
						r.draws++
					case aSide:
						r.aWins++
					default:
						r.bWins++
					}
				}
				results[j] = r
			}
		}()
	}
	for j := range pairs {
		jobs <- j
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"band", "a", "a_label", "b", "b_label", "runs", "a_win_rate", "b_win_rate", "draw_rate", "mean_rounds", "seed"}); err != nil {
		return err
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	for j, p := range pairs {
		r, n := results[j], float64(max(1, p.runs))
		if err := cw.Write([]string{p.band, p.a.ID, p.a.Loadout, p.b.ID, p.b.Loadout, strconv.Itoa(p.runs),
			f(float64(r.aWins) / n), f(float64(r.bWins) / n), f(float64(r.draws) / n), f(float64(r.rounds) / n),
			strconv.FormatUint(plan.Seed, 10)}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
