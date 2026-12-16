// Command gmsvgaps lists candidate gaps in a base game pack before startup
// overlays. Run from server: go run ./tools/gmsvgaps -data DIR -code GMSV_DIR.
// Add -runtime REFERENCE_PACK to inspect effective item and NPC definitions
// after startup overlays and flag empty or missing dispatch cases. Use a
// checkout matching the binary you are auditing, with its exact game pack.
// A Go string reference can be a stub. Check the actual dispatch, compile
// flags, reachable sources and persistence before treating a row as a defect.
//
// Use -catalog -data DIR -runtime REFERENCE_PACK to compare item entry points
// by ID. This mode does not read the C registration table or write game data.
// Use -manuals instead of -catalog for skill book definitions, spell pools,
// and species code matches. Training codes alone do not authorize a book.
// Use -exchanges for ExChangeMan fields by event block and slot. This lists
// configured alternatives, without simulating eligibility or event selection.
// Keep the TSV local. Its rows are candidates, not migration instructions.
package main

import (
	"flag"
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

func main() {
	pack := flag.String("data", "", "game data directory")
	code := flag.String("code", "", "GMSV directory containing function.c")
	overlay := flag.String("runtime", "", "apply server startup overlays from this reference pack and audit dispatch candidates")
	catalog := flag.Bool("catalog", false, "compare reference items with startup definitions by ID (requires -data and -runtime)")
	manuals := flag.Bool("manuals", false, "audit skill books and training codes (requires -data and -runtime)")
	exchanges := flag.Bool("exchanges", false, "list exchange reward slots and pet hand-ins (requires -data and -runtime)")
	flag.Parse()
	if *manuals && *catalog || *exchanges && (*manuals || *catalog) {
		log.Fatal("choose one of -manuals, -catalog or -exchanges")
	}
	if *catalog || *manuals || *exchanges {
		if *pack == "" || *overlay == "" {
			flag.Usage()
			os.Exit(2)
		}
		g, err := runtimeGame(*pack, *overlay)
		if err != nil {
			log.Fatal(err)
		}
		if *exchanges {
			if err := auditExchanges(os.Stdout, g); err != nil {
				log.Fatal(err)
			}
			return
		}
		ref, err := data.LoadReferenceItems(*overlay)
		if err != nil {
			log.Fatal(err)
		}
		if *manuals {
			if err := auditManuals(os.Stdout, os.Stderr, g, ref, *overlay); err != nil {
				log.Fatal(err)
			}
			return
		}
		if err := compareCatalogs(os.Stdout, os.Stderr, ref, g.Items); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *pack == "" || *code == "" {
		flag.Usage()
		os.Exit(2)
	}
	raw, err := os.ReadFile(filepath.Join(*code, "function.c"))
	if err != nil {
		log.Fatal(err)
	}
	registered := map[string]bool{}
	// Include conditional registrations. The selected server profile needs separate verification.
	pattern := regexp.MustCompile(`(?m)^[ \t]*\{[ \t]*\{[ \t]*"([A-Za-z0-9_]+)"`)
	for _, match := range pattern.FindAllSubmatch(raw, -1) {
		registered[string(match[1])] = true
	}
	if !registered["ExChangeManTalked"] || !registered["ITEM_useRecovery"] {
		log.Fatal("unsupported registration table")
	}
	refs, err := itemReferences("internal")
	if err != nil {
		log.Fatal(err)
	}
	items, err := data.LoadItems(*pack)
	if err != nil {
		log.Fatal(err)
	}
	dir := filepath.Join(*pack, "npc")
	npcs, err := data.LoadNPCs(dir)
	if err != nil {
		log.Fatal(err)
	}
	templates := data.LoadNPCTemplates(dir)
	if len(items) == 0 || len(npcs) == 0 || len(templates) == 0 {
		log.Fatal("incomplete item or NPC data")
	}
	if *overlay != "" {
		if err := runtimeAudit(*pack, *overlay, templates, refs, registered); err != nil {
			log.Fatal(err)
		}
		return
	}
	var rows []string
	for id, it := range items {
		if registered[it.UseFunc] && !refs[it.UseFunc] {
			rows = append(rows, fmt.Sprintf("item\t%s\t%d\t%s", it.UseFunc, id, it.Name))
		}
	}
	for _, n := range npcs {
		fn := templates[n.Type]
		if n.Function == "" && fn != "" && registered[fn+"Talked"] {
			rows = append(rows, fmt.Sprintf("npc\t%s\t%d,%d,%d\t%s", fn, n.Floor, n.X, n.Y, n.Name))
		}
	}
	sort.Strings(rows)
	fmt.Println("kind\tcallback\tid_or_location\tname")
	for _, row := range rows {
		fmt.Println(row)
	}
}

// Scan literals only so comments and tests cannot hide a missing callback.
func itemReferences(root string) (map[string]bool, error) {
	refs := map[string]bool{}
	files := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var scan scanner.Scanner
		scan.Init(files.AddFile(path, -1, len(src)), src, nil, 0)
		for {
			_, kind, literal := scan.Scan()
			if kind == token.EOF {
				break
			}
			if kind == token.STRING {
				name, err := strconv.Unquote(literal)
				if err != nil {
					return err
				}
				if strings.HasPrefix(name, "ITEM_") {
					refs[name] = true
				}
			}
		}
		if scan.ErrorCount > 0 {
			return fmt.Errorf("cannot scan %s", path)
		}
		return nil
	})
	return refs, err
}
