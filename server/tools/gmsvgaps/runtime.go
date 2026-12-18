package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"sa/server/internal/data"
)

// Replay the two reference-directory settings used together by 8801, in
// cmd/saserver startup order. Reject a partial overlay instead of quietly
// reporting the base definitions as the running configuration.
func runtimeGame(pack, overlay string) (*data.Game, error) {
	g, err := data.Load(pack)
	if err != nil {
		return nil, err
	}
	for _, apply := range []func(string) error{g.ApplyFishingArea, g.ApplyAngelMissionData, g.RestoreTearSeaFisher} {
		if err := apply(overlay); err != nil {
			return nil, err
		}
	}
	if _, err := g.RestoreHighLevelLoot(overlay); err != nil {
		return nil, fmt.Errorf("RestoreHighLevelLoot: %w", err)
	}
	if _, err := g.RestoreVerifiedCaptureAreas(overlay); err != nil {
		return nil, fmt.Errorf("RestoreVerifiedCaptureAreas: %w", err)
	}
	if _, err := g.RestoreGemTrainer(overlay); err != nil {
		return nil, fmt.Errorf("RestoreGemTrainer: %w", err)
	}
	if _, err := g.RestoreSpecialTrainers(overlay); err != nil {
		return nil, fmt.Errorf("RestoreSpecialTrainers: %w", err)
	}
	if _, err := g.RestoreQuestChainSources(overlay); err != nil {
		return nil, fmt.Errorf("RestoreQuestChainSources: %w", err)
	}
	if _, err := g.RestoreProfessionTeachers(overlay); err != nil {
		return nil, fmt.Errorf("RestoreProfessionTeachers: %w", err)
	}
	g.ApplyTrainingEconomy()
	return g, nil
}

// Inspect only the entry points. A nonempty case can still delegate to a
// stub. A missing case may be handled by a different path (e.g. NPC speech).
type dispatch map[string]bool

func (d dispatch) scan(path, method, field string, src any) error {
	f, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		return err
	}
	found := false
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != method || fn.Body == nil {
			continue
		}
		found = true
		add := func(x ast.Expr, active bool) {
			lit, ok := x.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return
			}
			name, err := strconv.Unquote(lit.Value)
			if err == nil && name != "" {
				d[name] = d[name] || active
			}
		}
		matches := func(x ast.Expr) bool { s, ok := x.(*ast.SelectorExpr); return ok && s.Sel.Name == field }
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			switch v := node.(type) {
			case *ast.SwitchStmt:
				if matches(v.Tag) {
					for _, st := range v.Body.List {
						c := st.(*ast.CaseClause)
						active := false
						for _, stmt := range c.Body {
							switch stmt.(type) {
							case *ast.ReturnStmt, *ast.EmptyStmt, *ast.BranchStmt:
							default:
								active = true
							}
						}
						for _, expr := range c.List {
							add(expr, active)
						}
					}
				}
			case *ast.BinaryExpr:
				if v.Op == token.EQL && matches(v.X) {
					add(v.Y, true)
				}
			}
			return true
		})
	}
	if !found {
		return fmt.Errorf("missing dispatch method %s in %s", method, path)
	}
	return nil
}

func runtimeAudit(pack, overlay string, templates map[string]string, refs, registered map[string]bool) error {
	field, battle, talk := dispatch{}, dispatch{}, dispatch{}
	for _, s := range []struct {
		d                 dispatch
		path, method, key string
	}{
		{field, "internal/world/itemuse.go", "itemUse", "UseFunc"},
		{battle, "internal/battle/item.go", "useItem", "ItemFunc"},
		{battle, "internal/battle/item2.go", "useItem2", "ItemFunc"},
		{talk, "internal/world/world.go", "talkNPC", "Function"},
	} {
		if err := s.d.scan(s.path, s.method, s.key, nil); err != nil {
			return err
		}
	}
	g, err := runtimeGame(pack, overlay)
	if err != nil {
		return err
	}
	var rows []string
	for id, it := range g.Items {
		fn := it.UseFunc
		if fn == "" {
			continue
		}
		kind := ""
		switch {
		case !refs[fn] && !registered[fn]:
			kind = "item-no-registration"
		case !refs[fn]:
			kind = "item-no-reference"
		case !field[fn] && !battle[fn]:
			kind = "item-check-dispatch"
		case it.Field != 1 && !field[fn]:
			kind = "item-check-field"
		case it.Field != 2 && !battle[fn]:
			kind = "item-check-battle"
		}
		if kind != "" {
			rows = append(rows, fmt.Sprintf("%s\t%s\t%d\t%s", kind, fn, id, it.Name))
		}
	}
	reference := data.LoadNPCTemplates(filepath.Join(overlay, "npc"))
	if len(reference) == 0 {
		return fmt.Errorf("empty reference NPC templates")
	}
	total := 0
	for _, list := range g.NPCs {
		for _, n := range list {
			total++
			kind, fn := npcGap(n, templates, reference, talk)
			if kind != "" {
				rows = append(rows, fmt.Sprintf("%s\t%s\t%d,%d,%d\t%s", kind, fn, n.Floor, n.X, n.Y, n.Name))
			}
		}
	}
	if total == 0 || len(g.Items) == 0 {
		return fmt.Errorf("empty runtime inventory")
	}
	sort.Strings(rows)
	fmt.Fprintf(os.Stderr, "runtime definitions: %d items, %d NPCs, %d candidates; verify flags, triggers and delegated handlers separately\n", len(g.Items), total, len(rows))
	fmt.Println("kind\tcallback\tid_or_location\tname")
	for _, row := range rows {
		fmt.Println(row)
	}
	return nil
}

func npcGap(n data.NPC, templates, reference map[string]string, talk dispatch) (string, string) {
	if n.Function != "" {
		if !talk[n.Function] {
			return "npc-check-talk", n.Function
		}
		return "", ""
	}
	if fn, exists := templates[n.Type]; exists {
		if fn == "" {
			return "npc-empty-functionset", n.Type
		}
		return "npc-unbound", fn
	}
	if fn := reference[n.Type]; fn != "" {
		return "npc-reference-only", fn
	}
	return "npc-no-template", n.Type
}
