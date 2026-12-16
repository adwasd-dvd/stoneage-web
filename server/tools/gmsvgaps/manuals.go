package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Report the first known definition gap. A complete pool can still dispatch
// an ineffective spell. Repeated entries count separately, as in skillMagic.
func manualDefinition(b *data.BattleData, sk *data.Skill) (string, string) {
	switch {
	case sk == nil:
		return "missing-skill", ""
	case battle.UnregisteredSkill(sk.Func):
		return "unregistered", ""
	case sk.Func != "PETSKILL_Combined":
		return "check-effect", ""
	}
	pool := sk.CombinedMagicPool()
	valid := 0
	for _, raw := range pool {
		if b.Magics[data.Atoi(raw)] != nil {
			valid++
		}
	}
	ratio := fmt.Sprintf("%d/%d", valid, len(pool))
	if valid == 0 {
		return "empty-pool", ratio
	}
	if valid < len(pool) {
		return "partial-pool", ratio
	}
	return "check-effect", ratio
}

func manualComparison(sk, ref *data.Skill) string {
	if sk == nil {
		return "missing-runtime"
	}
	if ref == nil {
		return "missing-reference"
	}
	if sk.Name != ref.Name || sk.Func != ref.Func || sk.Option != ref.Option || sk.Field != ref.Field || sk.Target != ref.Target {
		return "different-effect-definition"
	}
	if sk.TrainingCode != ref.TrainingCode || sk.TrainingCondition != ref.TrainingCondition {
		return "different-training"
	}
	return "same-effect-and-training"
}

// NPC_CHECKFREEPETSKILL uses CHAR_PETID, i.e. the live template number.
// Keep a code match separate from a name match, acquisition or prerequisites.
func codeMatches(temps map[int]*data.EnemyTemp, training *data.PetTraining, id int) string {
	if training == nil {
		return "no-overlay"
	}
	sk := training.Skills[id]
	if sk == nil {
		return "no-skill"
	}
	if sk.TrainingCode == "" {
		return "no-code-required"
	}
	if training.Codes == nil {
		return "no-table"
	}
	count := 0
	for key, code := range training.Codes {
		if pet := temps[key]; pet != nil && pet.Slot > 0 && strings.Contains(code, sk.TrainingCode) {
			count++
		}
	}
	return strconv.Itoa(count)
}

func auditManuals(out, summary io.Writer, g *data.Game, items map[int]*data.ItemDef, dir string) error {
	if len(items) == 0 || len(g.Items) == 0 {
		return fmt.Errorf("incomplete item definitions")
	}
	skills, err := data.LoadSkills(filepath.Join(dir, "petskill2.txt"))
	if err != nil {
		return err
	}
	refs, err := data.LoadEnemyTemps(filepath.Join(dir, "enemybase1.txt"))
	if err != nil {
		return err
	}
	names := map[int]string{}
	for _, ref := range refs {
		names[ref.TempNo] = ref.Name
	}
	if len(names) == 0 || len(skills) == 0 || g.Battle == nil || len(g.Battle.Temps) == 0 || len(g.Battle.Skills) == 0 {
		return fmt.Errorf("incomplete pet or skill definitions")
	}
	return writeManuals(out, summary, g, items, skills, names)
}

// Inspect configured menu entries only. A listed trainer may still require
// quest progress, materials, money or a particular student.
func manualShopFloors(g *data.Game, special bool) map[int]string {
	fn := "PetSkillShop"
	if special {
		fn = "NPC_FreePetSkill"
	}
	result := map[int]string{}
	for _, floor := range slices.Sorted(maps.Keys(g.NPCs)) {
		seen := map[int]bool{}
		for _, n := range g.NPCs[floor] {
			if n.Function != fn {
				continue
			}
			if _, ok := data.ArgField(n.Arg, "main_msg"); !ok {
				continue
			}
			list, _ := data.ArgField(n.Arg, "pet_skill")
			for _, raw := range strings.Split(list, ",") {
				if strings.TrimSpace(raw) == "" {
					continue
				}
				id := data.Atoi(raw)
				sk := g.Battle.Skills[id]
				if special {
					sk = g.SpecialTrainingSkill(floor, id)
				}
				if sk == nil || sk.Unlisted || seen[id] {
					continue
				}
				seen[id] = true
				if result[id] != "" {
					result[id] += ","
				}
				result[id] += strconv.Itoa(floor)
			}
		}
	}
	return result
}

func writeManuals(out, summary io.Writer, g *data.Game, items map[int]*data.ItemDef, refs map[int]*data.Skill, names map[int]string) error {
	b := g.Battle
	global := &data.PetTraining{Codes: g.PetSkillCodes, Skills: b.Skills}
	var fishing *data.PetTraining
	if g.FishingMarket != nil {
		fishing = g.FishingMarket.Training
	}
	floors := slices.Sorted(maps.Keys(g.TrainingFloors))
	header := []string{"item", "item_name", "reference_item", "skill_argument", "skill_name", "callback", "definition", "known_draws", "reference_skill", "training_code", "prerequisite", "native_templates", "global_matches", "fishing_matches", "fishing_same_name"}
	for _, floor := range floors {
		header = append(header, fmt.Sprintf("floor_%d_matches", floor))
	}
	header = append(header, "normal_shop_floors", "special_shop_floors")
	normal, special := manualShopFloors(g, false), manualShopFloors(g, true)
	matchedNames := map[int]*data.EnemyTemp{}
	for k, p := range b.Temps {
		if names[k] != "" && names[k] == p.Name {
			matchedNames[k] = p
		}
	}
	w := csv.NewWriter(out)
	w.Comma = '\t'
	if err := w.Write(header); err != nil {
		return err
	}
	counts := map[string]int{}
	n := 0
	for _, key := range slices.Sorted(maps.Keys(g.Items)) {
		def := g.Items[key]
		if def.UseFunc != "ITEM_useSkillCanned" {
			continue
		}
		n++
		id, err := strconv.Atoi(strings.TrimSpace(def.Argument))
		if err != nil {
			id = -1
		}
		sk := b.Skills[id]
		state, draws := manualDefinition(b, sk)
		counts[state]++
		identity, _ := catalogDiff(items[key], def)
		row := []string{strconv.Itoa(key), def.Name, identity, def.Argument, "", "", state, draws, manualComparison(sk, refs[id]), "", "", ""}
		if sk != nil {
			row[4], row[5], row[9], row[10] = sk.Name, sk.Func, sk.TrainingCode, sk.TrainingCondition
			native := 0
			for _, p := range b.Temps {
				if p.Slot > 0 && slices.Contains(p.Skills[:min(p.Slot, len(p.Skills))], id) {
					native++
				}
			}
			row[11] = strconv.Itoa(native)
		}
		row = append(row, codeMatches(b.Temps, global, id), codeMatches(b.Temps, fishing, id), codeMatches(matchedNames, fishing, id))
		for _, floor := range floors {
			row = append(row, codeMatches(b.Temps, g.TrainingFloors[floor], id))
		}
		row = append(row, normal[id], special[id])
		if err := w.Write(row); err != nil {
			return err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(summary, "manuals=%d definitions=%v; species counts only, not book permissions or obtainable pets\n", n, counts)
	return err
}
