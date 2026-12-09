// Command metasim runs batch battles for build research (#577). It loads the
// game data the way cmd/saserver does, builds characters, battle pets and
// mounts with the world's own setup (world.MetaSim), and fights leveling-spot
// encounters and battle NPCs with internal/battle under a fixed command
// policy and fixed seeds. It never starts a server or opens a database.
//
//	metasim -plan plan.json -config ../config.yaml -exprate 3 -out results.csv
//
// testdata/example-plan.json is a public plan (wild Lv1 pets and shop gear
// at Lv30 and Lv60) that reviewers can rerun from the server module
// directory (server/, where go.mod is):
//
//	cd server
//	go run ./tools/metasim -plan tools/metasim/testdata/example-plan.json \
//	    -config ../config.yaml -exprate 3 -out example.csv -duel-out example-duel.csv
//
// with STONEAGE_TEST_DATA and STONEAGE_FISHING_AREA_TEST_DATA set. Against
// the v0.2.3 gamedata and docs/ok-gmsv-data the output's SHA-256 is
// 22f1447fffd85a9f9d382c1ce9de0489894ec26df84049a19a7d438ac1940659; for
// example Lv30-wild-AGI wins 100% at abu6 with about 153,919 XP per hour.
// -duel-out also runs the plan's Lv60 round robin under the duel rules;
// example-duel.csv's SHA-256 is
// 569ae2a454996e0ecb9258a67ce2327cf02962edddf278266e1d6e009f0d123d, and
// Lv60-wild-BAL beats Lv60-wild-STR in 95% of 200 duels.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"sa/server/internal/data"
	"sa/server/internal/world"
)

func main() {
	planPath := flag.String("plan", "", "plan JSON (bands, builds, opponents)")
	dataDir := flag.String("data", os.Getenv("STONEAGE_TEST_DATA"), "original gamedata directory")
	packDir := flag.String("pack", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), "fishingAreaData / professionData reference pack, empty to skip")
	configPaths := flag.String("config", "", "config.yaml whose rules apply (comma-free single path); empty uses DefaultRules")
	expRate := flag.Float64("exprate", -1, "override rules.expRate (negative keeps the config value)")
	runs := flag.Int("runs", 0, "override the plan's runs per pair")
	only := flag.String("only", "", "only builds whose band is this name")
	workers := flag.Int("workers", 1, "parallel workers, each with its own harness")
	out := flag.String("out", "", "CSV output path (default stdout)")
	duelOut := flag.String("duel-out", "", "also run the plan's duels and write their CSV here")
	skipPvE := flag.Bool("skip-pve", false, "skip the build-versus-opponent batch")
	flag.Parse()
	if *planPath == "" || *dataDir == "" {
		flag.Usage()
		os.Exit(2)
	}
	plan, err := loadPlan(*planPath)
	if err != nil {
		log.Fatal(err)
	}
	if *runs > 0 {
		plan.Runs = *runs
	}
	rules := world.DefaultRules()
	if *configPaths != "" {
		if rules, err = configRules(*configPaths); err != nil {
			log.Fatal(err)
		}
	}
	if *expRate >= 0 {
		rules.ExpRate = *expRate
	}
	start := time.Now()
	game, err := loadGame(*dataDir, *packDir)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("game data loaded in %s; expRate %.2f shareExp %v enemyGuardRate %.2f battleSpeed %.2f",
		time.Since(start).Round(time.Millisecond), rules.ExpRate, rules.ShareExp, rules.EnemyGuardRate, rules.BattleSpeed)
	var duelW, pveW io.Writer
	if *duelOut != "" {
		f, err := os.Create(*duelOut)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		duelW = f
	}
	if !*skipPvE {
		pveW = os.Stdout
		if *out != "" {
			f, err := os.Create(*out)
			if err != nil {
				log.Fatal(err)
			}
			defer f.Close()
			pveW = f
		}
	}
	if err := execute(game, rules, plan, *only, max(1, *workers), duelW, pveW); err != nil {
		log.Fatal(err)
	}
	log.Printf("done in %s", time.Since(start).Round(time.Second))
}

// loadGame follows the data overlays of cmd/saserver.
func loadGame(dir, pack string) (*data.Game, error) {
	game, err := data.Load(dir)
	if err != nil {
		return nil, err
	}
	if pack != "" {
		if err := game.ApplyFishingArea(pack); err != nil {
			return nil, err
		}
		for _, apply := range []func(string) error{game.ApplyAngelMissionData, game.RestoreTearSeaFisher} {
			if err := apply(pack); err != nil && !os.IsNotExist(err) {
				log.Printf("warning: %v", err)
			}
		}
		for _, restore := range []func(string) (int, error){game.RestoreHighLevelLoot, game.RestoreVerifiedCaptureAreas,
			game.RestoreQuestChainSources, game.RestoreProfessionTeachers} {
			if _, err := restore(pack); err != nil {
				log.Printf("warning: %v", err)
			}
		}
		if _, err := game.RestoreGemTrainer(pack); err != nil {
			log.Printf("warning: %v", err)
		}
	}
	game.ApplyTrainingEconomy()
	runtime.GC()
	return game, nil
}

// configRules reads the battle-relevant part of a config.yaml rules section.
func configRules(path string) (world.Rules, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return world.Rules{}, err
	}
	var cfg struct {
		Rules struct {
			EquipmentExpRate *int     `yaml:"equipmentExpRate"`
			ExpRate          *float64 `yaml:"expRate"`
			ShareExp         *bool    `yaml:"shareExp"`
			DropRate         *float64 `yaml:"dropRate"`
			EncounterRate    *float64 `yaml:"encounterRate"`
			WalkSpeed        *float64 `yaml:"walkSpeed"`
			BattleSpeed      *float64 `yaml:"battleSpeed"`
			EnemyGuard       *float64 `yaml:"enemyGuardRate"`
			LevelUpPoints    *int     `yaml:"levelUpPoints"`
			TurnTime         *int     `yaml:"turnTime"`
		} `yaml:"rules"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return world.Rules{}, fmt.Errorf("%s: %w", path, err)
	}
	r, c := world.DefaultRules(), cfg.Rules
	set := func(dst *float64, v *float64) {
		if v != nil {
			*dst = *v
		}
	}
	if c.EquipmentExpRate != nil {
		r.EquipmentExpRate = *c.EquipmentExpRate
	}
	set(&r.ExpRate, c.ExpRate)
	set(&r.DropRate, c.DropRate)
	set(&r.EncounterRate, c.EncounterRate)
	set(&r.WalkSpeed, c.WalkSpeed)
	set(&r.BattleSpeed, c.BattleSpeed)
	set(&r.EnemyGuardRate, c.EnemyGuard)
	if c.ShareExp != nil {
		r.ShareExp = *c.ShareExp
	}
	if c.LevelUpPoints != nil {
		r.LevelUpPoints = *c.LevelUpPoints
	}
	if c.TurnTime != nil {
		r.TurnTime = time.Duration(*c.TurnTime) * time.Second
	}
	return r, nil
}

type pair struct {
	build Build
	band  Band
	sb    world.MetaSimBuild
	opp   *Opp
}

// Summary aggregates the runs of one build against one opponent.
type Summary struct {
	Runs, Wins, Timeouts               int
	Rounds, Events, Enemies            float64
	PlayerDowns, PetDowns, MountFalls  int
	CharXP, PetXP, MountXP             float64
	Seconds, HealsIn, HealsAfter       float64
	PetSkill, PetName, MountName, Note string
	PlayerMaxHP, PetMaxHP              int
}

func (s *Summary) add(o Outcome) {
	s.Runs++
	if o.Win {
		s.Wins++
	}
	if o.Timeout {
		s.Timeouts++
	}
	s.Rounds += float64(o.Rounds)
	s.Events += float64(o.Events)
	s.Enemies += float64(o.EnemyCount)
	if o.PlayerDown {
		s.PlayerDowns++
	}
	if o.PetDown {
		s.PetDowns++
	}
	if o.MountFell {
		s.MountFalls++
	}
	s.CharXP += float64(o.XP.Char)
	s.PetXP += float64(o.XP.Pet)
	s.MountXP += float64(o.XP.Mount)
	s.Seconds += o.Seconds
	s.HealsIn += float64(o.HealsInBattle)
	s.HealsAfter += float64(o.HealsAfter)
	s.PetSkill, s.PetName, s.MountName = o.PetSkill, o.PetName, o.Mount
	s.PlayerMaxHP, s.PetMaxHP = o.PlayerMax, o.PetMax
}

func (s *Summary) winRate() float64 { return float64(s.Wins) / float64(max(1, s.Runs)) }

func (s *Summary) perHour(v float64) float64 {
	if s.Seconds <= 0 {
		return 0
	}
	return v / s.Seconds * 3600
}

// score ranks pet skills in the pilot: XP per hour at leveling spots, then win
// rate and speed against battle NPCs.
func (s *Summary) score(area bool) float64 {
	if area {
		return s.perHour(s.CharXP) + s.winRate()
	}
	return s.winRate()*1000 - s.Rounds/float64(max(1, s.Runs))
}

func (sim *Sim) series(p pair, heal Heal, skill petSkillChoice, base uint64, tag string, n int) (Summary, error) {
	var sum Summary
	for i := 0; i < n; i++ {
		o, err := sim.run(seedFor(base, p.build.ID+tag, p.opp.ID, i), p.sb, heal, p.opp, skill)
		if err != nil {
			return sum, err
		}
		sum.add(o)
	}
	return sum, nil
}

// petSkills lists the usable battle skills of the build's pet.
func (sim *Sim) petSkills(sb world.MetaSimBuild) []petSkillChoice {
	if sb.Pet == nil {
		return []petSkillChoice{-1}
	}
	sim.ms.Reseed(0)
	b := sim.ms.NewBattle()
	m, err := sim.ms.Join(b, sb, 0)
	if err != nil || m.BattlePet() == nil {
		return []petSkillChoice{-1}
	}
	var out []petSkillChoice
	for i, s := range m.BattlePet().Skills {
		if s != nil && (s.Field == 0 || s.Field == 1) {
			out = append(out, petSkillChoice(i))
		}
	}
	if len(out) == 0 {
		out = []petSkillChoice{-1}
	}
	return out
}

// skillSlot finds the battle pet's skill slot by name.
func (sim *Sim) skillSlot(sb world.MetaSimBuild, name string) (petSkillChoice, bool) {
	sim.ms.Reseed(0)
	m, err := sim.ms.Join(sim.ms.NewBattle(), sb, 0)
	if err != nil || m.BattlePet() == nil {
		return -1, false
	}
	for i, s := range m.BattlePet().Skills {
		if s != nil && s.Name == name {
			return petSkillChoice(i), true
		}
	}
	return -1, false
}

func (sim *Sim) evaluate(p pair, plan *Plan) (Summary, error) {
	best, bestScore := petSkillChoice(-1), math.Inf(-1)
	choices := sim.petSkills(p.sb)
	if name := p.build.PetSkill; name != "" {
		if k, ok := sim.skillSlot(p.sb, name); ok {
			choices = []petSkillChoice{k}
		} else {
			return Summary{}, fmt.Errorf("build %s: pet has no skill %s", p.build.ID, name)
		}
	}
	if len(choices) == 1 {
		best = choices[0]
	} else {
		for _, k := range choices {
			pilot, err := sim.series(p, p.build.Heal, k, plan.Seed, "#pilot", plan.Pilot)
			if err != nil {
				return Summary{}, err
			}
			if sc := pilot.score(p.opp.area != nil); sc > bestScore {
				best, bestScore = k, sc
			}
		}
	}
	return sim.series(p, p.build.Heal, best, plan.Seed, "", plan.Runs)
}

// execute validates the plan once, then runs the duels (when duelW is set)
// and the build-versus-opponent batch (when pveW is set, i.e. without -skip-pve).
func execute(game *data.Game, rules world.Rules, plan *Plan, only string, workers int, duelW, pveW io.Writer) error {
	if err := plan.validate(); err != nil {
		return err
	}
	if duelW != nil {
		if err := runDuels(game, rules, plan, workers, duelW); err != nil {
			return err
		}
		log.Printf("duels done")
	}
	if pveW != nil {
		return runPlan(game, rules, plan, only, workers, pveW)
	}
	return nil
}

func runPlan(game *data.Game, rules world.Rules, plan *Plan, only string, workers int, w io.Writer) error {
	if err := plan.validate(); err != nil {
		return err
	}
	probe := newSim(game, rules, plan.MaxRounds)
	opps := map[string]*Opp{}
	for _, o := range plan.Opponents {
		r, err := probe.resolve(o)
		if err != nil {
			return err
		}
		opps[o.ID] = r
	}
	var pairs []pair
	var errs []error
	for _, b := range plan.Builds {
		if only != "" && b.Band != only {
			continue
		}
		band, ok := plan.band(b.Band)
		if !ok {
			return fmt.Errorf("build %s: unknown band %s", b.ID, b.Band)
		}
		sb, err := b.simBuild(band, rules)
		if err == nil {
			probe.ms.Reseed(0)
			_, err = probe.ms.Join(probe.ms.NewBattle(), sb, 0) // validate gear, pets and the mount once
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("build %s: %w", b.ID, err))
			continue
		}
		for _, o := range plan.Opponents {
			for _, ob := range o.Bands {
				if ob == b.Band {
					pairs = append(pairs, pair{build: b, band: band, sb: sb, opp: opps[o.ID]})
				}
			}
		}
	}
	for _, err := range errs {
		log.Printf("skipped: %v", err)
	}
	results := make([]Summary, len(pairs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	done := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sim := newSim(game, rules, plan.MaxRounds)
			for j := range jobs {
				s, err := sim.evaluate(pairs[j], plan)
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = fmt.Errorf("%s vs %s: %w", pairs[j].build.ID, pairs[j].opp.ID, err)
				}
				results[j] = s
				done++
				if done%20 == 0 || done == len(pairs) {
					log.Printf("%d/%d pairs", done, len(pairs))
				}
				mu.Unlock()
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
	return writeCSV(w, game, rules, pairs, results, plan)
}

func writeCSV(w io.Writer, game *data.Game, rules world.Rules, pairs []pair, results []Summary, plan *Plan) error {
	cw := csv.NewWriter(w)
	header := []string{"band", "level", "build", "loadout", "stats", "vit", "str", "tgh", "dex", "pet", "pet_grade", "mount", "mount_grade",
		"opponent", "opponent_name", "kind", "runs", "win_rate", "timeout_rate", "mean_rounds", "mean_enemies",
		"player_down_rate", "pet_down_rate", "mount_fall_rate", "char_xp_per_battle", "pet_xp_per_battle", "mount_xp_per_battle",
		"sec_per_battle", "walk_sec_per_battle", "battles_per_hour", "char_xp_per_hour", "pet_xp_per_hour", "mount_xp_per_hour",
		"heals_per_battle", "heal_cost_per_hour", "pet_skill", "player_max_hp", "pet_max_hp", "exp_rate", "seed"}
	if err := cw.Write(header); err != nil {
		return err
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	for i, p := range pairs {
		s := results[i]
		n := float64(max(1, s.Runs))
		grade := func(ps *PetSpec) (string, string) {
			if ps == nil {
				return "", ""
			}
			return ps.Name, ps.Grade
		}
		pet, petGrade := grade(p.build.Pet)
		mount, mountGrade := grade(p.build.Mount)
		heals := (s.HealsIn + s.HealsAfter) / n
		price := 0
		if def := game.Items[p.build.Heal.Item]; def != nil {
			price = def.Cost
		}
		battlesPerHour := 0.0
		if s.Seconds > 0 {
			battlesPerHour = n / s.Seconds * 3600
		}
		row := []string{p.band.Name, strconv.Itoa(p.band.Level), p.build.ID, p.build.Loadout, p.build.Stats,
			strconv.Itoa(p.sb.Vital), strconv.Itoa(p.sb.Str), strconv.Itoa(p.sb.Tgh), strconv.Itoa(p.sb.Dex),
			pet, petGrade, mount, mountGrade, p.opp.ID, p.opp.Name, p.opp.Kind, strconv.Itoa(s.Runs),
			f(s.winRate()), f(float64(s.Timeouts) / n), f(s.Rounds / n), f(s.Enemies / n),
			f(float64(s.PlayerDowns) / n), f(float64(s.PetDowns) / n), f(float64(s.MountFalls) / n),
			f(s.CharXP / n), f(s.PetXP / n), f(s.MountXP / n),
			f(s.Seconds / n), f(p.opp.walk), f(battlesPerHour), f(s.perHour(s.CharXP)), f(s.perHour(s.PetXP)), f(s.perHour(s.MountXP)),
			f(heals), f(heals * float64(price) * battlesPerHour), s.PetSkill, strconv.Itoa(s.PlayerMaxHP), strconv.Itoa(s.PetMaxHP),
			f(rules.ExpRate), strconv.FormatUint(plan.Seed, 10)}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
