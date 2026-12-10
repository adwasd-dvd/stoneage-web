// Command petskilldiff compares the default skills of every pet template a
// player can obtain with a reference data pack, and plans the fix (#581).
//
// A template is obtainable when it is
//   - catchable in an encounter area (group enemy with a capture flag),
//   - catchable in an NPC battle (enemyno / enemypetno with a capture flag),
//   - given by a pet box (ITEM_MysteriousGift),
//   - given by an NPC (AddPet, GetPet, transmigration Present),
//   - listed in the resident exchange file (-exchange), or
//   - listed in an extra input file (-temps).
//
// Template numbers differ between data packs, so a template is matched with
// the reference rows that have the same name and image. Reference rows that
// carry enemy-only skills (names starting with E) are not pet rows. When
// several rows remain, the one with the closest growth, attributes and
// resistances wins. Skills are compared by name, because the two petskill
// tables give some numbers to different skills.
//
// The fix gives every obtainable template attack (1) and guard (2) and the
// reference skills it lacks. Our own extra skills stay. New skills go into
// empty skill fields below the template's slot count, avoiding fields an
// enemy of that template weights in its tactics (wa), so wild enemies keep
// their behaviour. A template whose skills do not fit is left alone and
// listed as blocked.
//
// Usage:
//
//	go run ./tools/petskilldiff -data ../gamedata -ref <reference dir> \
//	    [-exchange internal/world/resident_pet_exchange.json] [-temps list.csv] [-all] \
//	    [-apply patched-enemybase1.txt]
//
// The table goes to stdout (tab separated), the summary to stderr. -apply
// writes a copy of our enemybase1.txt with the planned skills; other bytes
// are kept as they are.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// Skills every obtainable pet carries by default (PETSKILL_NORMALATTACK, PETSKILL_GUARD).
const skillAttack, skillGuard = 1, 2

// transSixPet is the enemy given at the sixth transmigration (world/transmigration.go).
const transSixPet = 2546

// skillField is the first skill column of an enemybase row (E_T_PETSKILL1 after the 6 names).
const skillField = 6 + 19

func main() {
	var o options
	flag.StringVar(&o.data, "data", "", "our gamedata directory")
	flag.StringVar(&o.ref, "ref", "", "reference data directory (enemybase1.txt and petskill2.txt, flat or under battle/)")
	flag.StringVar(&o.exchange, "exchange", "", "optional resident_pet_exchange.json")
	flag.StringVar(&o.temps, "temps", "", "optional file of extra template numbers (one per line, or CSV with -column)")
	flag.StringVar(&o.column, "column", "模板编号", "CSV column holding template numbers in -temps")
	flag.BoolVar(&o.all, "all", false, "list matching templates too, not only differences")
	flag.StringVar(&o.apply, "apply", "", "write our enemybase1.txt with the planned skills to this path")
	flag.Parse()
	if o.data == "" || o.ref == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(os.Stdout, os.Stderr, o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type options struct {
	data, ref, exchange, temps, column, apply string
	all                                       bool
}

func run(out, summary io.Writer, o options) error {
	bd, err := data.LoadBattle(o.data)
	if err != nil {
		return err
	}
	items, err := data.LoadItems(o.data)
	if err != nil {
		return err
	}
	npcs, err := data.LoadNPCs(filepath.Join(o.data, "npc"))
	if err != nil {
		return err
	}
	ref, refSkills, err := loadReference(o.ref)
	if err != nil {
		return err
	}
	src := Obtainable(bd, items, npcs)
	if o.exchange != "" {
		if err := addExchange(src, bd, o.exchange); err != nil {
			return err
		}
	}
	if o.temps != "" {
		ids, err := readTemps(o.temps, o.column)
		if err != nil {
			return err
		}
		for _, id := range ids {
			src.add(id, "input")
		}
	}
	rows := Compare(bd, ref, refSkills, src)
	writeTable(out, rows, bd, refSkills, o.all)
	writeSummary(summary, rows, bd, refSkills)
	if o.apply != "" {
		path := filepath.Join(o.data, "battle", "enemybase1.txt")
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		patched, n, refused := Apply(raw, rows)
		if err := os.WriteFile(o.apply, patched, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(summary, "wrote %s: %d rows changed, %d refused\n", o.apply, n, len(refused))
		for _, r := range refused {
			fmt.Fprintf(summary, "  refused %s\n", r)
		}
	}
	return nil
}

// loadReference reads the reference enemybase1.txt and petskill2.txt.
func loadReference(dir string) ([]*data.EnemyTemp, map[int]*data.Skill, error) {
	find := func(name string) string {
		for _, p := range []string{filepath.Join(dir, name), filepath.Join(dir, "battle", name)} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
		return filepath.Join(dir, name)
	}
	temps, err := data.LoadEnemyTemps(find("enemybase1.txt"))
	if err != nil {
		return nil, nil, err
	}
	skills, err := data.LoadSkills(find("petskill2.txt"))
	return temps, skills, err
}

// Sources maps a template number to how players obtain it.
type Sources map[int][]string

func (s Sources) add(temp int, how string) {
	if !slices.Contains(s[temp], how) {
		s[temp] = append(s[temp], how)
	}
}

var (
	reAddPet  = regexp.MustCompile(`(?:AddPet|GetPet)\s*:\s*([0-9,\s]+)`)
	rePresent = regexp.MustCompile(`Present\s*=\s*([0-9.\s]+)`)
	reEnemyNo = regexp.MustCompile(`enemy(?:pet)?no\s*:\s*([0-9,\s]+)`)
)

// Obtainable lists the templates players can obtain from encounters, NPC
// battles, pet boxes and NPC gifts.
func Obtainable(bd *data.BattleData, items map[int]*data.ItemDef, npcs []data.NPC) Sources {
	src := Sources{}
	give := func(enemy int, how string) {
		if e := bd.Enemies[enemy]; e != nil && bd.Temps[e.TempNo] != nil {
			src.add(e.TempNo, how)
		}
	}
	catch := func(enemy int, how string) {
		if e := bd.Enemies[enemy]; e != nil && e.PetFlag != 0 && bd.Temps[e.TempNo] != nil {
			src.add(e.TempNo, how)
		}
	}
	for _, a := range bd.Areas {
		groups := slices.Clone(a.Groups)
		if a.EventGroup > 0 {
			groups = append(groups, a.EventGroup)
		}
		for _, gid := range groups {
			g := bd.Groups[gid]
			if g == nil {
				continue
			}
			for i, id := range g.Enemies {
				if g.Probs[i] > 0 {
					catch(id, "encount")
				}
			}
		}
	}
	for _, def := range items {
		if def.UseFunc != "ITEM_MysteriousGift" {
			continue
		}
		parts := strings.Split(def.Argument, "|")
		n := min(20, data.Atoi(parts[0]), len(parts)-1)
		for _, p := range parts[1 : max(0, n)+1] {
			give(data.Atoi(p), "box")
		}
	}
	numbers := func(s, sep string) []int {
		var out []int
		for _, f := range strings.Split(s, sep) {
			if f = strings.TrimSpace(f); f != "" {
				out = append(out, data.Atoi(f))
			}
		}
		return out
	}
	for _, n := range npcs {
		for _, m := range reAddPet.FindAllStringSubmatch(n.Arg, -1) {
			for _, id := range numbers(m[1], ",") {
				give(id, "npc")
			}
		}
		if n.Function == "Transmigration" {
			for _, m := range rePresent.FindAllStringSubmatch(n.Arg, -1) {
				for _, id := range numbers(m[1], ".") {
					give(id, "npc")
				}
			}
		}
		for _, m := range reEnemyNo.FindAllStringSubmatch(n.Arg, -1) {
			for _, id := range numbers(m[1], ",") {
				catch(id, "npc-battle")
			}
		}
	}
	give(transSixPet, "npc")
	return src
}

func addExchange(src Sources, bd *data.BattleData, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var f struct {
		Entries []struct {
			Template int `json:"template_id"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	for _, e := range f.Entries {
		if bd.Temps[e.Template] != nil {
			src.add(e.Template, "exchange")
		}
	}
	return nil
}

// readTemps reads template numbers, one per line, or from a CSV column.
func readTemps(path, column string) ([]int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(b), "\ufeff")))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	col := 0
	var out []int
	for i, rec := range recs {
		if i == 0 {
			if k := slices.Index(rec, column); k >= 0 {
				col = k
				continue
			}
		}
		if col < len(rec) {
			if n, err := strconv.Atoi(strings.TrimSpace(rec[col])); err == nil {
				out = append(out, n)
			}
		}
	}
	return out, nil
}

// Diff categories.
const (
	CatSame             = "same"
	CatNoRef            = "no-ref"
	CatEnemyRef         = "ref-enemy-only"
	CatEmpty            = "empty"
	CatMissingBasic     = "missing-basic"
	CatMissingSignature = "missing-signature"
	CatUnmapped         = "ref-skill-unmapped"
	CatOursOnly         = "ours-only"
	CatAmbiguous        = "ambiguous"
)

// Row is one obtainable template compared with its reference row.
type Row struct {
	Temp             *data.EnemyTemp
	Sources          []string
	Ref              *data.EnemyTemp
	Candidates       []int
	Categories       []string
	MissingBasic     []int
	MissingSignature []int // our numbers for reference skills (other than attack and guard) our template lacks
	Unmapped         []int // reference skills not restored: no skill of that name here, undefined in the reference table, or on a row that names undefined skills
	OursOnly         []int // our skills (other than attack and guard) the reference row lacks
	Fixed            [7]int
	Changed          bool
	Blocked          string // why the planned skills were not applied
	Notes            []string
}

// Compare matches every obtainable template with the reference and plans its skills.
func Compare(bd *data.BattleData, ref []*data.EnemyTemp, refSkills map[int]*data.Skill, src Sources) []Row {
	type key struct {
		name  string
		image int
	}
	byKey := map[key][]*data.EnemyTemp{}
	seen := map[int]bool{}
	for _, t := range ref {
		if seen[t.TempNo] { // ENEMYTEMP_getEnemyTempArrayFromTempNo: the first row with a number wins
			continue
		}
		seen[t.TempNo] = true
		k := key{strings.TrimSpace(t.Name), t.Image}
		byKey[k] = append(byKey[k], t)
	}
	ourByName := map[string]int{}
	for id, s := range bd.Skills {
		n := strings.TrimSpace(s.Name)
		if old, ok := ourByName[n]; !ok || id < old {
			ourByName[n] = id
		}
	}
	refName := func(id int) string {
		if s := refSkills[id]; s != nil {
			return strings.TrimSpace(s.Name)
		}
		return ""
	}
	ourName := func(id int) string {
		if s := bd.Skills[id]; s != nil {
			return strings.TrimSpace(s.Name)
		}
		return ""
	}
	// same reports our skill o and reference skill s as one skill: the same name,
	// or the same number with a decorated name (改, [不可传]) or no reference name.
	same := func(o, s int) bool {
		a, b := ourName(o), refName(s)
		return a != "" && a == b || o == s && (b == "" || a != "" && (strings.Contains(a, b) || strings.Contains(b, a)))
	}
	enemyRow := func(t *data.EnemyTemp) bool {
		return slices.ContainsFunc(present(t.Skills[:]), func(s int) bool { return strings.HasPrefix(refName(s), "E") })
	}
	weighted := map[int][7]bool{}
	for _, e := range bd.Enemies {
		w := weighted[e.TempNo]
		for i, v := range tactic(e.Tactics, "wa", len(w)) {
			w[i] = w[i] || v > 0
		}
		weighted[e.TempNo] = w
	}
	var temps []int
	for id := range src {
		temps = append(temps, id)
	}
	sort.Ints(temps)
	var rows []Row
	for _, id := range temps {
		t := bd.Temps[id]
		if t == nil {
			continue
		}
		r := Row{Temp: t, Sources: src[id], Fixed: t.Skills}
		ours := present(t.Skills[:])
		if len(ours) == 0 {
			r.Categories = append(r.Categories, CatEmpty)
		}
		for _, s := range []int{skillAttack, skillGuard} {
			if !slices.Contains(ours, s) {
				r.MissingBasic = append(r.MissingBasic, s)
			}
		}
		if len(r.MissingBasic) > 0 {
			r.Categories = append(r.Categories, CatMissingBasic)
		}
		cands := byKey[key{strings.TrimSpace(t.Name), t.Image}]
		var usable []*data.EnemyTemp
		for _, c := range cands {
			r.Candidates = append(r.Candidates, c.TempNo)
			if !enemyRow(c) {
				usable = append(usable, c)
			}
		}
		r.Ref = closest(t, usable)
		switch {
		case len(cands) == 0:
			r.Categories = append(r.Categories, CatNoRef)
		case r.Ref == nil:
			r.Categories = append(r.Categories, CatEnemyRef)
		default:
			if tied(t, r.Ref, usable) {
				r.Categories = append(r.Categories, CatAmbiguous)
			}
			theirs := present(r.Ref.Skills[:])
			// A row that names skills its own table lacks is not a usable pet row
			// there; its other skills are listed but not restored.
			clean := !slices.ContainsFunc(theirs, func(s int) bool { return refName(s) == "" })
			for _, s := range theirs {
				if s == skillAttack || s == skillGuard || slices.ContainsFunc(ours, func(o int) bool { return same(o, s) }) {
					continue
				}
				n := refName(s)
				mine, ok := ourByName[n]
				switch {
				case n == "":
					ok = false
					r.Notes = append(r.Notes, fmt.Sprintf("ref %d is not in the reference petskill table (our %d is %s)", s, s, ourName(s)))
				case !clean:
					r.Notes = append(r.Notes, fmt.Sprintf("ref %d %s not restored: the reference row names undefined skills", s, n))
				case same(s, s):
					mine, ok = s, true
				case !ok:
					r.Notes = append(r.Notes, fmt.Sprintf("ref %d %s has no skill of that name here (our %d is %s)", s, n, s, ourName(s)))
				default:
					r.Notes = append(r.Notes, fmt.Sprintf("ref %d %s is our %d", s, n, mine))
				}
				if ok && clean {
					r.MissingSignature = append(r.MissingSignature, mine)
				} else {
					r.Unmapped = append(r.Unmapped, s)
				}
			}
			for _, o := range ours {
				if o != skillAttack && o != skillGuard && !slices.ContainsFunc(theirs, func(s int) bool { return same(o, s) }) {
					r.OursOnly = append(r.OursOnly, o)
				}
			}
			if len(r.MissingSignature) > 0 {
				r.Categories = append(r.Categories, CatMissingSignature)
			}
			if len(r.Unmapped) > 0 {
				r.Categories = append(r.Categories, CatUnmapped)
			}
			if len(r.OursOnly) > 0 {
				r.Categories = append(r.Categories, CatOursOnly)
			}
		}
		add := append(slices.Clone(r.MissingBasic), r.MissingSignature...)
		r.Fixed, r.Blocked = Plan(t, add, weighted[t.TempNo])
		r.Changed = r.Blocked == "" && r.Fixed != t.Skills
		if len(r.Categories) == 0 {
			r.Categories = []string{CatSame}
		}
		rows = append(rows, r)
	}
	return rows
}

// Plan puts the added skills into empty skill fields below the template's slot
// count. Fields an enemy of this template weights in its tactics are not used,
// so wild enemies keep choosing the same actions.
func Plan(t *data.EnemyTemp, add []int, weighted [7]bool) ([7]int, string) {
	fixed := t.Skills
	if len(add) == 0 {
		return fixed, ""
	}
	limit := len(fixed)
	if t.Slot > 0 && t.Slot < limit {
		limit = t.Slot
	}
	var free []int
	busy := 0
	for i := 0; i < limit; i++ {
		switch {
		case fixed[i] >= 0:
		case weighted[i]:
			busy++
		default:
			free = append(free, i)
		}
	}
	if len(free) < len(add) {
		return t.Skills, fmt.Sprintf("needs %d free fields, has %d below slot %d (%d more weighted by enemy tactics)", len(add), len(free), limit, busy)
	}
	for i, s := range add {
		fixed[free[i]] = s
	}
	return fixed, ""
}

// Apply fills the planned new skills into a raw enemybase1.txt. Only the
// fields that were empty in the plan's template and are still empty in the
// row are written; the GBK names are kept byte for byte (a GBK trail byte is
// never a comma). A template number on more than one row, or a planned field
// that is no longer empty, is refused and listed instead of written.
func Apply(raw []byte, rows []Row) ([]byte, int, []string) {
	type edit struct{ fields map[int]int }
	plans := map[int]edit{}
	for _, r := range rows {
		if !r.Changed {
			continue
		}
		e := edit{fields: map[int]int{}}
		for k, s := range r.Fixed {
			if r.Temp.Skills[k] < 0 && s >= 0 {
				e.fields[k] = s
			}
		}
		plans[r.Temp.TempNo] = e
	}
	lines := bytes.Split(raw, []byte("\n"))
	rowNo := func(line []byte) (int, [][]byte, bool) {
		body := bytes.TrimRight(line, "\r")
		if t := bytes.TrimSpace(body); len(t) == 0 || t[0] == '#' {
			return 0, nil, false
		}
		c := bytes.Split(body, []byte(","))
		if len(c) < 6+33 {
			return 0, nil, false
		}
		return data.Atoi(strings.TrimSpace(string(c[6]))), c, true
	}
	seen := map[int]int{}
	for _, line := range lines {
		if id, _, ok := rowNo(line); ok {
			seen[id]++
		}
	}
	var refused []string
	for id := range plans {
		if seen[id] != 1 {
			refused = append(refused, fmt.Sprintf("%d: on %d rows", id, seen[id]))
			delete(plans, id)
		}
	}
	changed := 0
	for i, line := range lines {
		id, c, ok := rowNo(line)
		e, planned := plans[id]
		if !ok || !planned {
			continue
		}
		var busy []string
		for k := range e.fields {
			if old := strings.TrimSpace(string(c[skillField+k])); old != "" && data.Atoi(old) >= 0 {
				busy = append(busy, fmt.Sprintf("field %d holds %s", k, old))
			}
		}
		if len(busy) > 0 {
			sort.Strings(busy)
			refused = append(refused, fmt.Sprintf("%d: %s", id, strings.Join(busy, ", ")))
			continue
		}
		for k, s := range e.fields {
			c[skillField+k] = []byte(strconv.Itoa(s))
		}
		body := bytes.TrimRight(line, "\r")
		lines[i] = append(bytes.Join(c, []byte(",")), line[len(body):]...)
		changed++
	}
	sort.Strings(refused)
	return bytes.Join(lines, []byte("\n")), changed, refused
}

// tactic reads one key of an enemy's tactics, as battle.tactic does.
func tactic(opt, key string, n int) []int {
	out := make([]int, n)
	for _, part := range strings.Split(opt, "|") {
		k, v, ok := strings.Cut(part, ":")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		for i, s := range strings.Split(v, ";") {
			if i >= n {
				break
			}
			out[i], _ = strconv.Atoi(strings.TrimSpace(s))
		}
	}
	return out
}

func present(skills []int) []int {
	var out []int
	for _, s := range skills {
		if s >= 0 && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// distance compares growth, attributes, resistances and skill slots.
func distance(a, b *data.EnemyTemp) int {
	abs := func(x int) int { return max(x, -x) }
	d := abs(a.InitNum-b.InitNum) + abs(a.LvUpPoint-b.LvUpPoint) + abs(a.Slot-b.Slot)
	for i := range a.Base {
		d += abs(a.Base[i] - b.Base[i])
	}
	for i := range a.Attr {
		d += abs(a.Attr[i] - b.Attr[i])
	}
	for i := range a.Status {
		d += abs(a.Status[i] - b.Status[i])
	}
	return d
}

// closest picks the candidate with identical skill numbers, else the smallest
// distance; ties go to the lower template number.
func closest(t *data.EnemyTemp, cands []*data.EnemyTemp) *data.EnemyTemp {
	var best *data.EnemyTemp
	for _, c := range cands {
		if slices.Equal(present(c.Skills[:]), present(t.Skills[:])) {
			return c
		}
		if best == nil || distance(t, c) < distance(t, best) ||
			distance(t, c) == distance(t, best) && c.TempNo < best.TempNo {
			best = c
		}
	}
	return best
}

// tied reports another candidate as close as the chosen one but with other skills.
func tied(t, chosen *data.EnemyTemp, cands []*data.EnemyTemp) bool {
	if slices.Equal(present(chosen.Skills[:]), present(t.Skills[:])) {
		return false
	}
	for _, c := range cands {
		if c != chosen && distance(t, c) == distance(t, chosen) &&
			!slices.Equal(present(c.Skills[:]), present(chosen.Skills[:])) {
			return true
		}
	}
	return false
}

func writeTable(out io.Writer, rows []Row, bd *data.BattleData, refSkills map[int]*data.Skill, all bool) {
	fmt.Fprintln(out, strings.Join([]string{"template", "name", "image", "sources", "ours", "ref_template", "ref_candidates",
		"ref", "categories", "missing_basic", "missing_signature", "ref_unmapped", "ours_only", "planned", "blocked", "notes"}, "\t"))
	for _, r := range rows {
		if !all && len(r.Categories) == 1 && r.Categories[0] == CatSame {
			continue
		}
		refNo, refList := "", ""
		if r.Ref != nil {
			refNo, refList = strconv.Itoa(r.Ref.TempNo), skillList(r.Ref.Skills[:], refSkills)
		}
		planned := ""
		if r.Changed {
			planned = skillList(r.Fixed[:], bd.Skills)
		}
		fmt.Fprintln(out, strings.Join([]string{strconv.Itoa(r.Temp.TempNo), strings.TrimSpace(r.Temp.Name), strconv.Itoa(r.Temp.Image),
			strings.Join(r.Sources, ","), skillList(r.Temp.Skills[:], bd.Skills), refNo, ints(r.Candidates), refList,
			strings.Join(r.Categories, ","), ints(r.MissingBasic), skillList(r.MissingSignature, bd.Skills),
			skillList(r.Unmapped, refSkills), skillList(r.OursOnly, bd.Skills), planned, r.Blocked,
			strings.Join(r.Notes, "; ")}, "\t"))
	}
}

func writeSummary(w io.Writer, rows []Row, bd *data.BattleData, refSkills map[int]*data.Skill) {
	counts := map[string]int{}
	oursOnly := map[int][]int{}
	changed := 0
	var blocked []string
	for _, r := range rows {
		for _, c := range r.Categories {
			counts[c]++
		}
		for _, id := range r.OursOnly {
			oursOnly[id] = append(oursOnly[id], r.Temp.TempNo)
		}
		if r.Changed {
			changed++
		}
		if r.Blocked != "" {
			blocked = append(blocked, fmt.Sprintf("%d %s: %s", r.Temp.TempNo, strings.TrimSpace(r.Temp.Name), r.Blocked))
		}
	}
	fmt.Fprintf(w, "obtainable templates: %d\n", len(rows))
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "  %-18s %d\n", k, counts[k])
	}
	fmt.Fprintf(w, "planned changes: %d templates\n", changed)
	fmt.Fprintf(w, "blocked: %d\n", len(blocked))
	for _, b := range blocked {
		fmt.Fprintf(w, "  %s\n", b)
	}
	ids := make([]int, 0, len(oursOnly))
	for id := range oursOnly {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	fmt.Fprintln(w, "ours-only skills (skill, reference name: templates):")
	for _, id := range ids {
		ourName, refName := "?", "absent"
		if s := bd.Skills[id]; s != nil {
			ourName = strings.TrimSpace(s.Name)
		}
		if s := refSkills[id]; s != nil {
			refName = strings.TrimSpace(s.Name)
		}
		fmt.Fprintf(w, "  %d %s (ref: %s): %s\n", id, ourName, refName, ints(oursOnly[id]))
	}
}

func skillList(ids []int, skills map[int]*data.Skill) string {
	var parts []string
	for _, id := range ids {
		if id < 0 {
			continue
		}
		name := "?"
		if s := skills[id]; s != nil {
			name = strings.TrimSpace(s.Name)
		}
		parts = append(parts, fmt.Sprintf("%d %s", id, name))
	}
	return strings.Join(parts, ",")
}

func ints(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}
