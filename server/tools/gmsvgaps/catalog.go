package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// Compare selected definition fields before a handler scan. A shared ID can
// describe different goods. Name/image/type mirror data.sameCatalogItem.
func catalogDiff(a, b *data.ItemDef) (string, string) {
	if a == nil {
		return "runtime-only", ""
	}
	if b == nil {
		return "reference-only", ""
	}
	var changed []string
	add := func(name string, diff bool) {
		if diff {
			changed = append(changed, name)
		}
	}
	add("name", a.Name != b.Name)
	add("image", a.Image != b.Image)
	add("type", a.Type != b.Type)
	kind := "entry-difference"
	if len(changed) > 0 {
		kind = "identity-difference"
	}
	add("secret", a.SecretName != b.SecretName)
	add("field", a.Field != b.Field)
	add("target", a.Target != b.Target)
	add("level", a.Level != b.Level)
	add("use", a.UseFunc != b.UseFunc)
	add("attach", a.AttachFunc != b.AttachFunc)
	add("detach", a.DetachFunc != b.DetachFunc)
	add("revive", a.DieRelifeFunc != b.DieRelifeFunc)
	add("argument", a.Argument != b.Argument)
	add("uses", a.Uses != b.Uses)
	// MM necklaces and fusion food read the rolled modifiers, not Argument.
	add("mods", a.Mods != b.Mods)
	add("pile", a.InitialPile != b.InitialPile || a.CanPile != b.CanPile)
	add("requirements", a.NeedStr != b.NeedStr || a.NeedDex != b.NeedDex || a.NeedTrans != b.NeedTrans || a.NeedProfession != b.NeedProfession)
	if len(changed) == 0 {
		kind = "same-entry"
	}
	return kind, strings.Join(changed, ",")
}

type entryCounts struct {
	total, field, battle, battleGear, emptyUse int
}

// CHAR_ItemUse selects equipment before UseFunc. Count definition candidates,
// not owned items or successful uses. Special handlers (e.g. 2884 on the map),
// pet gear, client versions and character eligibility need separate checks.
func (c *entryCounts) describe(it *data.ItemDef) []string {
	if it == nil {
		return []string{"", "", "", "", ""}
	}
	c.total++
	gear := data.EquipSlot(it.Type) >= 0
	action := "other"
	switch {
	case gear:
		action = "equip"
	case (it.Type == data.ItemOther || it.Type == data.ItemDish) && it.UseFunc != "":
		action = "use"
	}
	var modes []string
	if action != "other" {
		if it.Field != 1 {
			c.field++
			modes = append(modes, "map")
		}
		if it.Field != 2 {
			c.battle++
			modes = append(modes, "battle")
			if gear {
				c.battleGear++
				if it.UseFunc == "" {
					c.emptyUse++
				}
			}
		}
	}
	return []string{it.Name, strconv.Itoa(it.Type), it.UseFunc, action, strings.Join(modes, ",")}
}

func compareCatalogs(out, summary io.Writer, ref, live map[int]*data.ItemDef) error {
	if len(ref) == 0 || len(live) == 0 {
		return fmt.Errorf("empty reference or runtime item catalog")
	}
	ids := maps.Clone(ref)
	maps.Copy(ids, live)
	w := csv.NewWriter(out)
	w.Comma = '\t'
	header := []string{"id", "classification", "changed"}
	for _, side := range []string{"reference", "runtime"} {
		for _, field := range []string{"name", "type", "callback", "route", "contexts"} {
			header = append(header, side+"_"+field)
		}
	}
	if err := w.Write(header); err != nil {
		return err
	}
	counts := map[string]int{}
	var a, b entryCounts
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		x, y := ref[id], live[id]
		kind, changes := catalogDiff(x, y)
		counts[kind]++
		row := []string{strconv.Itoa(id), kind, changes}
		row = append(row, a.describe(x)...)
		row = append(row, b.describe(y)...)
		if err := w.Write(row); err != nil {
			return err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	for _, kind := range slices.Sorted(maps.Keys(counts)) {
		fmt.Fprintf(summary, "%s=%d\n", kind, counts[kind])
	}
	fmt.Fprintln(summary, "Type-based candidates only. Verify special routes (2884 map action), clients, eligibility and sources separately.")
	for i, c := range []entryCounts{a, b} {
		fmt.Fprintf(summary, "%s candidates: total=%d map=%d battle=%d battle-equipment=%d battle-equipment-without-use=%d\n", []string{"reference", "runtime"}[i], c.total, c.field, c.battle, c.battleGear, c.emptyUse)
	}
	return nil
}
