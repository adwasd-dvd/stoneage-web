package main

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// Keep duplicate and empty draw slots. Locations and slots are one-based;
// group is zero except for DelPet:EVDEL, which uses the matched EVENT group.
// ID is an item, enemy (GetPet), or template (DelPet). Quoted tokens retain
// the level and event-pet filters. "all" applies only to matching pets.
func auditExchanges(out io.Writer, g *data.Game) error {
	if len(g.NPCs) == 0 || g.Battle == nil || len(g.Items) == 0 || len(g.Battle.Enemies) == 0 || len(g.Battle.Temps) == 0 {
		return fmt.Errorf("incomplete exchange data")
	}
	w := bufio.NewWriter(out)
	fmt.Fprintln(w, "floor\tnpc_index\tx\ty\tblock\tevent\ttype\tfield\tgroup\tslot\ttoken\tid\tcount\tcheck")
	for _, floor := range slices.Sorted(maps.Keys(g.NPCs)) {
		for i, n := range g.NPCs[floor] {
			if n.Function != "ExChangeMan" {
				continue
			}
			for k, b := range strings.Split(n.Arg, "EventEnd") {
				event, _ := data.ArgField(b, "EventNo")
				typ, _ := data.ArgField(b, "TYPE")
				for _, field := range []string{"GetItem", "GetRandItem", "GetPet", "DelPet"} {
					spec, ok := data.ArgField(b, field)
					if !ok {
						continue
					}
					emit := func(group, slot int, tok string) {
						id, count, check := exchangeToken(g, field, tok)
						fmt.Fprintf(w, "%d\t%d\t%d\t%d\t%d\t%q\t%q\t%s\t%d\t%d\t%q\t%s\t%s\t%s\n", floor, i+1, n.X, n.Y, k+1, event, typ, field, group, slot, tok, id, count, check)
					}
					if field == "DelPet" && strings.Contains(spec, "EVDEL") {
						ev, _ := data.ArgField(b, "EVENT")
						for j, group := range strings.Split(ev, ",") {
							for slot, c := range strings.Split(group, "&") {
								if strings.Contains(c, "PET") {
									emit(j+1, slot+1, c)
								}
							}
						}
						continue
					}
					for slot, tok := range strings.Split(spec, ",") {
						if field != "DelPet" || strings.Contains(tok, "PET") {
							emit(0, slot+1, tok)
						}
					}
				}
			}
		}
	}
	return w.Flush()
}

// Mirror exFixedItem/exDrawItem (strict decimal) and exGetPet/parseExPet
// (C-style numeric prefixes) without importing the running world.
func exchangeToken(g *data.Game, field, tok string) (id, count, check string) {
	raw := strings.TrimSpace(tok)
	if raw == "" {
		return "-", "-", "empty"
	}
	count = "1"
	check = "ok"
	switch field {
	case "DelPet":
		_, tail, _ := strings.Cut(tok, "-")
		num, qty, star := strings.Cut(tail, "*")
		temp := data.Atoi(num)
		if g.Battle.Temps[temp] == nil {
			check = "missing-template"
		}
		if !strings.Contains(tok, "*") {
			count = "all"
		} else if star {
			n := data.Atoi(qty)
			count = strconv.Itoa(n)
			if n <= 0 {
				check = "invalid-count"
			}
		}
		return strconv.Itoa(temp), count, check
	case "GetPet":
		enemy := data.Atoi(tok)
		if en := g.Battle.Enemies[enemy]; en == nil {
			check = "missing-enemy"
		} else if g.Battle.Temps[en.TempNo] == nil {
			check = "missing-template"
		} else if _, err := strconv.Atoi(raw); err != nil {
			check = "atoi"
		}
		return strconv.Itoa(enemy), count, check
	}
	if field == "GetItem" {
		num, qty, star := strings.Cut(raw, "*")
		raw = strings.TrimSpace(num)
		if star {
			n, err := strconv.Atoi(strings.TrimSpace(qty))
			if err != nil || n <= 0 || n > data.BagSlots {
				check = "invalid-count"
				count = "-"
			} else {
				count = strconv.Itoa(n)
			}
		}
	}
	item, err := strconv.Atoi(raw)
	if err != nil || item < 0 {
		return "-", "-", "invalid-item"
	}
	if g.Items[item] == nil {
		check = "missing-item"
	}
	return strconv.Itoa(item), count, check
}
