package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientClickPicksTopSprite(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/hit_order.mjs", filepath.Join(served, "field.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("click order: %v\n%s", err, output)
		}
	})
}

// Only the exact old build is touched; anything else keeps its own picking.
func TestHitOrderPatchGuards(t *testing.T) {
	source, err := os.ReadFile("../../../client/src/field.ts")
	if err != nil {
		t.Skip("client source is not in this checkout")
	}
	if patchHitOrder(source) != nil {
		t.Error("the current client must be left alone")
	}
	collect := `gx: Math.round(ax), gy: Math.round(ay), tx: 1, ty: 1 });
        if (a !== s) this.actorRects.push([a, q.x, q.y, q.x + q.w, q.y + q.h]);
`
	draw := `    for (const c of after.get(-1) ?? []) out.push(c.q);
    objects.forEach((o, i) => {
      out.push(o.q);
      for (const c of after.get(i) ?? []) out.push(c.q);
    });
`
	old := collect + draw
	patched := patchHitOrder([]byte(old))
	if patched == nil || strings.Contains(string(patched), "a !== s") || strings.Count(string(patched), "forEach(draw)") != 2 {
		t.Fatalf("old build not patched:\n%s", patched)
	}
	for name, body := range map[string]string{
		"patched":       string(patched),
		"collect only":  collect,
		"draw only":     draw,
		"collect twice": collect + old,
		"draw twice":    old + draw,
		"CRLF":          strings.ReplaceAll(old, "\n", "\r\n"),
	} {
		if patchHitOrder([]byte(body)) != nil {
			t.Errorf("%s: must be left alone", name)
		}
	}
}
