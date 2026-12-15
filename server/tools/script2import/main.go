// Command script2import checks the second community script pack against the
// server data and translates scripts into the native script library format
// (version 2, the same format used for the first pack).
//
//	go run ./tools/script2import -src <pack dir> -data <gamedata dir> -report <dir> -library <out.json>
//
// The raw pack is not part of the repository. The report directory gets a
// per-script validation table (validation.csv) and an aggregate summary.
package main

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

type entry struct {
	ID, Rel, Title, Category, Encoding string
	Hash, Shape                        string
	DuplicateOf                        string
	OldOverlap                         string
	Program                            *program
	Report                             *report
}

func main() {
	src := flag.String("src", "", "directory of the community pack (UTF-8 .txt scripts)")
	dataDir := flag.String("data", "", "server gamedata directory")
	fishingData := flag.String("fishing-data", "", "optional fishing area data used by the target world")
	commandsPath := flag.String("commands", "internal/activities/script_commands.json", "native action registry")
	reportDir := flag.String("report", "", "write validation.csv and summary.md here")
	library := flag.String("library", "", "write the pilot programs as a native script library")
	pilotList := flag.String("pilot", "", "file listing pack-relative paths or IDs to publish (one per line); empty selects automatically")
	allCandidates := flag.Bool("all-candidates", false, "check every ok/fixable source independently; requires -report and -library")
	pilotMax := flag.Int("pilot-max", 30, "maximum number of pilot programs")
	oldIndex := flag.String("old-index", "", "first pack index (脚本索引.json) for overlap reporting")
	oldRoutes := flag.String("old-routes", "", "first pack route hints (旧路线线索.json) for overlap reporting")
	oldLibrary := flag.String("old-library", "", "generated ASSA native library")
	oldPilot := flag.String("old-pilot", "", "ASSA program ID to revalidate as a linear route")
	assemble := flag.Bool("assemble", false, "assemble -old-library, -existing-pilot and -batch into -library")
	existingPilot := flag.String("existing-pilot", "", "existing native script2 pilot library for assembly")
	batch := flag.String("batch", "", "reviewed shared-route library for assembly")
	replayPath := flag.String("replay", "", "isolated pilot replay results (JSON lines); passing programs get a pending contract")
	flag.Parse()
	if *allCandidates && (*assemble || *oldPilot != "" || *pilotList != "" || *replayPath != "" || *reportDir == "" || *library == "") {
		log.Fatal("-all-candidates 需要 -report 和 -library，不能指定试点、回放或合成模式")
	}
	if *assemble {
		if err := assembleLibrary(*library, *oldLibrary, *existingPilot, *batch); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *src == "" || *dataDir == "" {
		log.Fatal("需要 -src 和 -data")
	}
	g, err := data.Load(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	if *fishingData != "" {
		if err := g.ApplyFishingArea(*fishingData); err != nil {
			log.Fatal(err)
		}
	}
	w := newWorld(g)
	items := newItemResolver(g)
	entries, err := load(*src, items, w)
	if err != nil {
		log.Fatal(err)
	}
	if *oldIndex != "" && *oldRoutes != "" {
		if err := markOverlap(entries, *oldIndex, *oldRoutes); err != nil {
			log.Fatal(err)
		}
	}
	if *allCandidates {
		if err := exportCandidates(entries, *commandsPath, *library, *reportDir, g); err != nil {
			log.Fatal(err)
		}
		return
	}
	var pilot []*entry
	if *pilotList != "" {
		pilot, err = listedPilot(entries, *pilotList)
		if err != nil {
			log.Fatal(err)
		}
	} else {
		pilot = selectPilot(entries, *pilotMax)
	}
	if *reportDir != "" {
		if err := writeReport(*reportDir, entries, pilot); err != nil {
			log.Fatal(err)
		}
	}
	replay := map[string]replayResult{}
	if *replayPath != "" {
		if replay, err = loadReplay(*replayPath); err != nil {
			log.Fatal(err)
		}
	}
	if *oldPilot != "" {
		e, err := loadOldRoute(*oldLibrary, *oldPilot, w)
		if err != nil {
			log.Fatal(err)
		}
		pilot = append(pilot, e)
	}
	if *library != "" {
		if err := writeLibrary(*library, *commandsPath, pilot, g, replay); err != nil {
			log.Fatal(err)
		}
	}
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.status()]++
	}
	fmt.Printf("脚本 %d 个：%v；试点 %d 个\n", len(entries), counts, len(pilot))
}

func (e *entry) status() string {
	if e.DuplicateOf != "" {
		return "duplicate"
	}
	if e.Report == nil {
		return "unreadable"
	}
	return e.Report.status()
}

func newItemResolver(g *data.Game) itemResolver {
	names := map[string]bool{}
	feathers := map[int]string{} // destination floor → village name
	for _, def := range g.Items {
		if def == nil || def.Name == "" {
			continue
		}
		names[def.Name] = true
		args := strings.Fields(def.Argument)
		if def.UseFunc != "ITEM_useWarp" || !strings.Contains(def.Name, "羽毛") || len(args) < 4 {
			continue
		}
		if floor, err := strconv.Atoi(args[1]); err == nil && g.Floors[floor] != nil {
			name := g.Floors[floor].Name
			if village := g.Floors[floor/100*100]; village != nil {
				name += "|" + village.Name
			}
			feathers[floor] = name
		}
	}
	return func(name string) (string, int) {
		name = strings.TrimSpace(name)
		if name == "" {
			return "", 0
		}
		if names[name] {
			return name, 1
		}
		match, n := "", 0
		for full := range names {
			if strings.Contains(full, name) {
				match, n = full, n+1
			}
		}
		if n == 0 {
			return featherByDestination(feathers, name)
		}
		if n != 1 {
			match = ""
		}
		return match, n
	}
}

// featherByDestination reads the pack's travel feather names (`飞行至福尔德村的
// 羽毛`, often shortened to `行至福尔` or `至福`). This server names them all
// 精灵的羽毛 and keeps the destination in the item argument, which the native
// runtime matches as feather:<floor>.
func featherByDestination(feathers map[int]string, name string) (string, int) {
	place := name
	for _, prefix := range []string{"飞行至", "行至", "至"} {
		if rest, ok := strings.CutPrefix(place, prefix); ok {
			place = rest
			break
		}
	}
	for _, suffix := range []string{"的羽毛", "羽毛", "的", "村"} {
		place = strings.TrimSuffix(place, suffix)
	}
	if place == "" {
		return "", 0
	}
	match, villages := 0, map[string]bool{}
	for floor, names := range feathers {
		if strings.Contains(names, place) {
			if match == 0 || floor < match {
				match = floor
			}
			villages[names] = true
		}
	}
	if len(villages) != 1 {
		return "", 0
	}
	return "feather:" + strconv.Itoa(match), 1
}

func load(root string, items itemResolver, w *world) ([]*entry, error) {
	var entries []*entry
	byHash, byShape := map[string]string{}, map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".txt") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		sum := sha256.Sum256([]byte(rel))
		e := &entry{ID: "s2-" + hex.EncodeToString(sum[:])[:12], Rel: rel, Title: title(rel), Category: category(rel)}
		content := sha256.Sum256(raw)
		e.Hash = hex.EncodeToString(content[:])
		e.Encoding = "UTF-8"
		if !utf8.Valid(raw) {
			e.Encoding = "非 UTF-8"
		} else if strings.ContainsRune(string(raw), utf8.RuneError) {
			e.Encoding = "UTF-8（含替换字符）"
		}
		entries = append(entries, e)
		if prev := byHash[e.Hash]; prev != "" {
			e.DuplicateOf = prev
			return nil
		}
		byHash[e.Hash] = e.ID
		if !utf8.Valid(raw) {
			return nil
		}
		lines := parseSource(string(raw))
		var shape strings.Builder
		for _, l := range lines {
			if c := commands[l.cmd]; c != "say" && c != "client" && c != "delay" {
				shape.WriteString(l.cmd + " " + l.rest + "\n")
			}
		}
		shapeSum := sha256.Sum256([]byte(shape.String()))
		e.Shape = hex.EncodeToString(shapeSum[:])
		if prev := byShape[e.Shape]; prev != "" && shape.Len() > 0 {
			e.DuplicateOf = prev
			return nil
		}
		byShape[e.Shape] = e.ID
		e.Program = translate(lines, items)
		e.Report = w.validate(e.Program)
		return nil
	})
	sort.Slice(entries, func(i, j int) bool { return entries[i].Rel < entries[j].Rel })
	return entries, err
}

var titleNoise = strings.NewReplacer("Θ", "", "ㄖ", "", "§", "", "①", "", "②", "", "③", "", "④", "", "⑤", "", "⑥", "", "⑦", "", "→", "→")

func title(rel string) string {
	stem := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	t := strings.TrimSpace(titleNoise.Replace(stem))
	if t == "" {
		return stem
	}
	return t
}

// category follows the pack's folders; the beginner pack mixes topics and is
// classified by the folder and file names.
// Only export display labels below the pack root. The category and
// filename are already represented by the menu group and script title.
func playerFolder(rel string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 3 {
		return ""
	}
	var labels []string
	for _, name := range parts[1 : len(parts)-1] {
		if len(name) > 3 && name[0] >= 'A' && name[0] <= 'Z' && strings.HasPrefix(name[1:], "-[") {
			name = name[2:]
		}
		name = strings.Trim(name, " 【】[]")
		if name == "" || name == "." || name == ".." {
			continue
		}
		labels = append(labels, name)
	}
	return strings.Join(labels, " › ")
}

func category(rel string) string {
	top, _, _ := strings.Cut(rel, "/")
	byTop := map[string]string{"【交通脚本】": "交通", "【勇者任务交通系列】": "交通", "【智能飞机】": "交通", "【练功脚本】": "练级",
		"【捕捉脚本】": "抓宠", "【转生脚本】": "转生", "【任务脚本】": "任务", "【玛蕾菲雅】": "宠物培养", "【料理合成】": "料理合成",
		"【素材脚本】": "素材", "【贝壳系列】": "贝壳", "【红暴系列】": "红暴", "【赚钱脚本】": "赚钱", "【族战脚本】": "族战", "【其他脚本】": "其他"}
	if c := byTop[top]; c != "" {
		return c
	}
	for _, k := range []struct{ key, cat string }{{"交通", "交通"}, {"练", "练级"}, {"捕", "抓宠"}, {"抓", "抓宠"}, {"转生", "转生"},
		{"MM", "宠物培养"}, {"任务", "任务"}, {"料理", "料理合成"}, {"合成", "料理合成"}} {
		if strings.Contains(rel, k.key) {
			return k.cat
		}
	}
	return "其他"
}

func markOverlap(entries []*entry, indexPath, routesPath string) error {
	var index struct {
		Files []struct{ ID, Title, Category string }
	}
	var routes struct {
		Routes []struct {
			ID       string
			Segments []struct{ Floor *int }
		}
	}
	for path, v := range map[string]any{indexPath: &index, routesPath: &routes} {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, v); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	titles := map[string]string{}
	for _, f := range index.Files {
		titles[f.ID] = f.Title
	}
	type old struct {
		id     string
		floors []int
	}
	var olds []old
	for _, r := range routes.Routes {
		var floors []int
		for _, s := range r.Segments {
			if s.Floor != nil && (len(floors) == 0 || floors[len(floors)-1] != *s.Floor) {
				floors = append(floors, *s.Floor)
			}
		}
		if len(floors) >= 2 {
			olds = append(olds, old{r.ID, floors})
		}
	}
	for _, e := range entries {
		if e.Report == nil || len(e.Report.Floors) < 2 {
			continue
		}
		mine := e.Report.Floors
		best, bestScore := "", 0.0
		for _, o := range olds {
			if o.floors[0] != mine[0] || o.floors[len(o.floors)-1] != mine[len(mine)-1] {
				continue
			}
			score := jaccard(o.floors, mine)
			if score > bestScore {
				best, bestScore = o.id, score
			}
		}
		if bestScore >= 0.6 {
			e.OldOverlap = fmt.Sprintf("%s %s (%.0f%%)", best, titles[best], bestScore*100)
		}
	}
	return nil
}

func jaccard(a, b []int) float64 {
	sa, sb := map[int]bool{}, map[int]bool{}
	for _, v := range a {
		sa[v] = true
	}
	for _, v := range b {
		sb[v] = true
	}
	both := 0
	for v := range sa {
		if sb[v] {
			both++
		}
	}
	return float64(both) / float64(len(sa)+len(sb)-both)
}

// pilotQuota gives the priority topics room in an automatic pilot batch.
var pilotQuota = []struct {
	cat string
	n   int
}{{"练级", 8}, {"交通", 10}, {"抓宠", 4}, {"宠物培养", 2}, {"转生", 3}, {"任务", 3}}

func pilotReady(e *entry) bool { return pilotBlock(e) == "" }

func pilotBlock(e *entry) string {
	if e.DuplicateOf != "" || e.Report == nil || e.Program == nil {
		return "missing_or_duplicate"
	}
	r := e.Report
	if s := r.status(); s != "ok" && s != "fixable" {
		return s
	}
	if r.Unexplained > 0 {
		return "unexplained_transition"
	}
	if r.DialogUnverified > 0 {
		return "unverified_dialog"
	}
	if len(r.Floors) == 0 {
		return "no_floor"
	}
	for _, w := range r.Warnings {
		if w.Kind != "repair" {
			return "warning:" + w.Kind
		}
	}
	if r.Warps+r.Coords == 0 || entryPoint(e) == nil {
		return "no_entry"
	}
	return ""
}

func selectPilot(entries []*entry, limit int) []*entry {
	var out []*entry
	picked := map[*entry]bool{}
	rank := func(cat string) []*entry {
		var list []*entry
		for _, e := range entries {
			if e.Category == cat && pilotReady(e) && !picked[e] {
				list = append(list, e)
			}
		}
		sort.SliceStable(list, func(i, j int) bool {
			a, b := list[i].Report, list[j].Report
			// Verified NPC interactions are the scarcest and most valuable part.
			if ta, tb := a.Talks+a.Keywords > 0, b.Talks+b.Keywords > 0; ta != tb {
				return ta
			}
			if (a.status() == "ok") != (b.status() == "ok") {
				return a.status() == "ok"
			}
			if len(a.Repairs) != len(b.Repairs) {
				return len(a.Repairs) < len(b.Repairs)
			}
			return a.Warps+a.Talks > b.Warps+b.Talks
		})
		return list
	}
	for _, q := range pilotQuota {
		for _, e := range rank(q.cat) {
			if len(out) >= limit || picked[e] {
				break
			}
			if n := countCat(out, q.cat); n >= q.n {
				break
			}
			picked[e] = true
			out = append(out, e)
		}
	}
	// Fill the remaining room one script per topic at a time.
	for added := true; added && len(out) < limit; {
		added = false
		for _, q := range pilotQuota {
			if list := rank(q.cat); len(list) > 0 && len(out) < limit {
				picked[list[0]] = true
				out = append(out, list[0])
				added = true
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out
}

func countCat(list []*entry, cat string) int {
	n := 0
	for _, e := range list {
		if e.Category == cat {
			n++
		}
	}
	return n
}

func listedPilot(entries []*entry, path string) ([]*entry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	byRel := map[string]*entry{}
	for _, e := range entries {
		byRel[e.Rel] = e
		byRel[e.ID] = e
	}
	var out []*entry
	seen := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		e := byRel[line]
		if e == nil {
			return nil, fmt.Errorf("试点清单中的脚本不存在：%s", line)
		}
		if !pilotReady(e) {
			return nil, fmt.Errorf("试点清单中的脚本未通过校验：%s（%s）", line, e.status())
		}
		if seen[e.ID] {
			return nil, fmt.Errorf("试点清单重复引用 %s", e.ID)
		}
		seen[e.ID] = true
		out = append(out, e)
	}
	return out, nil
}

func entryPoint(e *entry) *startPoint {
	if e.Program.start != nil {
		return e.Program.start
	}
	floor := 0
	for _, s := range e.Program.steps {
		if len(s) == 0 {
			continue
		}
		switch s[0] {
		case "waitmap":
			if floor == 0 {
				floor, _ = strconv.Atoi(s[1])
			}
		case "walkpos", "chmap":
			if floor == 0 {
				return nil
			}
			x, _ := strconv.Atoi(s[1])
			y, _ := strconv.Atoi(s[2])
			return &startPoint{floor, x, y}
		}
	}
	return nil
}

func joinInts(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, " ")
}

func firstFindings(list []finding, n int) string {
	var out []string
	for _, f := range list {
		if len(out) == n {
			out = append(out, fmt.Sprintf("…共 %d 条", len(list)))
			break
		}
		if f.Line > 0 {
			out = append(out, fmt.Sprintf("L%d %s", f.Line, f.Detail))
		} else {
			out = append(out, f.Detail)
		}
	}
	return strings.Join(out, "；")
}

func writeReport(dir string, entries []*entry, pilot []*entry) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.Create(filepath.Join(dir, "validation.csv"))
	if err != nil {
		return err
	}
	defer file.Close()
	file.WriteString("\ufeff")
	out := csv.NewWriter(file)
	inPilot := map[*entry]bool{}
	for _, e := range pilot {
		inPilot[e] = true
	}
	out.Write([]string{"id", "category", "path", "title", "status", "pilot", "encoding", "maps", "missing_maps", "coords", "bad_coords",
		"warps", "bad_warps", "talks", "talk_no_npc", "keywords", "dialogs", "dialog_unverified", "transitions", "unexplained",
		"unsupported", "repairs", "errors", "warnings", "duplicate_of", "old_pack_overlap", "implicit_talk_hints"})
	for _, e := range entries {
		row := []string{e.ID, e.Category, e.Rel, e.Title, e.status(), strconv.FormatBool(inPilot[e]), e.Encoding}
		if r := e.Report; r != nil {
			var unsupported []string
			for cmd, n := range r.Unsupported {
				unsupported = append(unsupported, fmt.Sprintf("%s×%d", cmd, n))
			}
			sort.Strings(unsupported)
			row = append(row, joinInts(r.Maps), joinInts(r.MissingMaps), strconv.Itoa(r.Coords), strconv.Itoa(r.BadCoords),
				strconv.Itoa(r.Warps), strconv.Itoa(r.BadWarps), strconv.Itoa(r.Talks), strconv.Itoa(r.TalkNoNPC), strconv.Itoa(r.Keywords),
				strconv.Itoa(r.Dialogs), strconv.Itoa(r.DialogUnverified), strconv.Itoa(r.Transitions), strconv.Itoa(r.Unexplained),
				strings.Join(unsupported, " "), firstFindings(r.Repairs, 5), firstFindings(r.Errors, 5), firstFindings(r.Warnings, 5))
		} else {
			row = append(row, make([]string, 17)...)
		}
		hints := ""
		if e.Report != nil {
			hints = strings.Join(e.Report.TalkHints, "；")
		}
		row = append(row, e.DuplicateOf, e.OldOverlap, hints)
		out.Write(row)
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "summary.md"), []byte(summary(entries, pilot)+segmentAnalysis(entries)), 0o644)
}

func summary(entries []*entry, pilot []*entry) string {
	var b strings.Builder
	status, byCat := map[string]int{}, map[string]map[string]int{}
	unsupported, unsupportedFiles := map[string]int{}, map[string]int{}
	missing := map[int]int{}
	overlap := 0
	var coords, badCoords, warps, badWarps, talks, noNPC, dialogs, unverified, repairs int
	for _, e := range entries {
		s := e.status()
		status[s]++
		if byCat[e.Category] == nil {
			byCat[e.Category] = map[string]int{}
		}
		byCat[e.Category][s]++
		if e.OldOverlap != "" {
			overlap++
		}
		r := e.Report
		if r == nil || e.DuplicateOf != "" {
			continue
		}
		for cmd, n := range r.Unsupported {
			unsupported[cmd] += n
			unsupportedFiles[cmd]++
		}
		for _, m := range r.MissingMaps {
			missing[m]++
		}
		coords += r.Coords
		badCoords += r.BadCoords
		warps += r.Warps
		badWarps += r.BadWarps
		talks += r.Talks
		noNPC += r.TalkNoNPC
		dialogs += r.Dialogs
		unverified += r.DialogUnverified
		repairs += len(r.Repairs)
	}
	fmt.Fprintf(&b, "# 脚本2 校验汇总\n\n脚本 %d 个。\n\n## 状态\n\n", len(entries))
	for _, s := range []string{"ok", "fixable", "unsupported", "broken", "duplicate", "unreadable"} {
		fmt.Fprintf(&b, "- %s：%d\n", s, status[s])
	}
	fmt.Fprintf(&b, "\n## 分类\n\n| 分类 | ok | fixable | unsupported | broken | duplicate |\n|---|---|---|---|---|---|\n")
	var cats []string
	for c := range byCat {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		m := byCat[c]
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d |\n", c, m["ok"], m["fixable"], m["unsupported"], m["broken"], m["duplicate"])
	}
	fmt.Fprintf(&b, "\n## 数据核对\n\n- 坐标 %d 个，不可走或越界 %d 个\n- 切换地图 %d 个，不是本服传送点或去向不符 %d 个\n- 朝向对话 %d 次，方向上没有 NPC %d 次\n- 对话框等待 %d 次，文字未能在本服 NPC 数据里找到 %d 次\n- 自动修正 %d 处\n- 与旧包路线重叠（起止地图相同、途经地图相似度≥60%%）：%d 个\n",
		coords, badCoords, warps, badWarps, talks, noNPC, dialogs, unverified, repairs, overlap)
	var ms []int
	for m := range missing {
		ms = append(ms, m)
	}
	sort.Slice(ms, func(i, j int) bool {
		return missing[ms[i]] > missing[ms[j]] || missing[ms[i]] == missing[ms[j]] && ms[i] < ms[j]
	})
	fmt.Fprintf(&b, "\n## 本服不存在的地图（按脚本数）\n\n")
	if len(ms) == 0 {
		fmt.Fprintf(&b, "- 无：脚本确认的地图编号在本服数据里都存在\n")
	}
	for i, m := range ms {
		if i == 40 {
			fmt.Fprintf(&b, "- …共 %d 张\n", len(ms))
			break
		}
		fmt.Fprintf(&b, "- %d：%d 个脚本\n", m, missing[m])
	}
	fmt.Fprintf(&b, "\n## 未支持的指令（次数 / 脚本数）\n\n")
	var cmds []string
	for c := range unsupported {
		cmds = append(cmds, c)
	}
	sort.Slice(cmds, func(i, j int) bool {
		return unsupportedFiles[cmds[i]] > unsupportedFiles[cmds[j]] ||
			unsupportedFiles[cmds[i]] == unsupportedFiles[cmds[j]] && cmds[i] < cmds[j]
	})
	for _, c := range cmds {
		fmt.Fprintf(&b, "- %s：%d / %d\n", c, unsupported[c], unsupportedFiles[c])
	}
	fmt.Fprintf(&b, "\n## 试点（%d 个）\n\n", len(pilot))
	for _, e := range pilot {
		fmt.Fprintf(&b, "- %s %s【%s】%s，修正 %d 处\n", e.ID, e.Title, e.Category, e.status(), len(e.Report.Repairs))
	}
	return b.String()
}

func writeLibrary(path, commandsPath string, pilot []*entry, g *data.Game, replay map[string]replayResult) error {
	raw, err := os.ReadFile(commandsPath)
	if err != nil {
		return err
	}
	var registry struct{ Commands, Settings map[string]string }
	if err := json.Unmarshal(raw, &registry); err != nil {
		return err
	}
	type native struct {
		Folder      string                     `json:"folder,omitempty"`
		ID          string                     `json:"id"`
		Title       string                     `json:"title"`
		Category    string                     `json:"category"`
		Purpose     string                     `json:"purpose"`
		Floor       int                        `json:"floor"`
		Anchor      [2]int                     `json:"anchor"`
		Entries     []any                      `json:"entries"`
		LegacyNotes []string                   `json:"legacy_notes,omitempty"`
		RunMinutes  int                        `json:"run_minutes,omitempty"`
		Contract    *activities.ScriptContract `json:"contract,omitempty"`
		Segments    []string                   `json:"segments,omitempty"`
		Steps       [][]string                 `json:"steps"`
		SourceLines []int                      `json:"source_lines"`
	}
	convert := func(rel string, steps [][]string, lines []int) ([][]string, []int, error) {
		var out [][]string
		var outLines []int
		for pc, s := range steps {
			if len(s) == 0 {
				continue
			}
			op, args := s[0], s[1:]
			var step []string
			if op == "set" && len(args) > 0 && registry.Settings[args[0]] != "" {
				step = append([]string{registry.Settings[args[0]]}, args[1:]...)
			} else if action := registry.Commands[op]; action != "" {
				step = append([]string{action}, args...)
			} else {
				return nil, nil, fmt.Errorf("%s 第 %d 行：没有原生动作 %q", rel, lines[pc], op)
			}
			out = append(out, step)
			outLines = append(outLines, lines[pc])
		}
		return out, outLines, nil
	}
	place := func(floor int, at [2]int) []any {
		return []any{map[string]any{"floor": floor, "anchor": []int{at[0], at[1]}}}
	}
	programs := []native{}
	for _, e := range pilot {
		start := entryPoint(e)
		n := native{ID: e.ID, Folder: playerFolder(e.Rel), Title: e.Title, Category: e.Category, Floor: start.floor, Anchor: [2]int{start.x, start.y},
			Entries: place(start.floor, [2]int{start.x, start.y}), Purpose: purpose(e)}
		r, replayed := replay[e.ID]
		n.Contract = inferContract(g, e, r, replayed)
		for _, f := range e.Report.Repairs {
			n.LegacyNotes = append(n.LegacyNotes, fmt.Sprintf("第 %d 行：%s", f.Line, f.Detail))
		}
		segs := splitSegments(e.Program)
		if len(segs) < 2 {
			if n.Steps, n.SourceLines, err = convert(e.Rel, e.Program.steps, e.Program.lines); err != nil {
				return err
			}
			programs = append(programs, n)
			continue
		}
		// A multi-phase program becomes a composite that runs its segments
		// in order; each segment is a program with its own contract.
		walks := 0
		for _, seg := range segs {
			walks += max(1, len(seg.points))
		}
		var parts []native
		var contracts []*activities.ScriptContract
		for i, seg := range segs {
			part := native{ID: fmt.Sprintf("%s-%d", e.ID, i+1), Category: activities.SegmentCategory,
				Title: fmt.Sprintf("%s（%d/%d %s）", e.Title, i+1, len(segs), phaseLabels[seg.phase]),
				Floor: seg.floor, Anchor: seg.at, Entries: place(seg.floor, seg.at)}
			part.Purpose = fmt.Sprintf("「%s」的第 %d 段（%s）：从地图 %d 出发，到地图 %d 结束。可单独运行，也可由组合脚本按顺序调用。",
				e.Title, i+1, phaseLabels[seg.phase], seg.floor, seg.endFloor)
			share := float64(max(1, len(seg.points))) / float64(walks)
			part.Contract = segmentContract(g, e, seg, n.Contract, share, i == len(segs)-1)
			if part.Steps, part.SourceLines, err = convert(e.Rel, seg.steps, seg.lines); err != nil {
				return err
			}
			part.RunMinutes = max(5, 2*part.Contract.Consumes.Minutes)
			contracts = append(contracts, part.Contract)
			parts = append(parts, part)
			n.Segments = append(n.Segments, part.ID)
			n.Steps = append(n.Steps, []string{registry.Commands["run"], part.ID})
			n.SourceLines = append(n.SourceLines, seg.lines[0])
		}
		combined := activities.CombineContracts(contracts)
		combined.Evidence = fmt.Sprintf("由 %d 个片段组成；%s", len(segs), n.Contract.Evidence)
		combined.Requires.At = n.Contract.Requires.At
		if n.Contract.Produces.At != nil {
			combined.Produces.At = n.Contract.Produces.At
		}
		if n.Contract.Consumes.Minutes > 0 {
			combined.Consumes.Minutes = n.Contract.Consumes.Minutes
		}
		n.Contract = combined
		n.RunMinutes = max(5, 2*combined.Consumes.Minutes)
		n.Purpose += fmt.Sprintf("（由 %d 个片段组成）", len(segs))
		programs = append(programs, n)
		programs = append(programs, parts...)
	}
	// One program per line keeps reviews and diffs readable.
	var b strings.Builder
	b.WriteString("{\"version\":2,\"programs\":[\n")
	for i, n := range programs {
		line, err := json.Marshal(n)
		if err != nil {
			return err
		}
		b.Write(line)
		if i < len(programs)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("]}\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// purpose describes what the translated program actually does: many capture
// and training scripts of the pack only walk to the spot and leave the
// fighting to the helper's own settings.
func purpose(e *entry) string {
	capture, encounter := false, false
	for _, s := range e.Program.steps {
		if len(s) >= 3 && s[0] == "set" && s[2] != "0" {
			switch s[1] {
			case "自动捉宠":
				capture = true
			case "快速遇敌", "原地遇敌", "走动遇敌":
				encounter = true
			}
		}
	}
	switch {
	case capture:
		return "前往「" + e.Title + "」的地点并自动捕捉。"
	case encounter:
		return "前往「" + e.Title + "」的地点并原地遇敌练级。"
	case strings.HasPrefix(e.ID, "assa-"):
		return "按核对后的旧库路线前往「" + e.Title + "」标出的目的地。"
	case e.Category == "交通":
		return "按脚本2路线前往「" + e.Title + "」标出的目的地。"
	}
	return "按脚本2路线走到「" + e.Title + "」的目的地点；脚本本身只负责路线，到达后的练级或捕捉由角色自己的设置决定。"
}
