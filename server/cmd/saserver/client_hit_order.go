package main

// patchHitOrder makes clicks and hover pick the sprite drawn on top (#2746).
// Older H5 builds list the clickable rectangles in arrival order; this lists
// them as they are drawn, as client/src/field.ts does. Clients that already
// do so, or that match only in part, get nil.
func patchHitOrder(field []byte) []byte {
	return replaceClientScript(field,
		`gx: Math.round(ax), gy: Math.round(ay), tx: 1, ty: 1 });
        if (a !== s) this.actorRects.push([a, q.x, q.y, q.x + q.w, q.y + q.h]);
`, `gx: Math.round(ax), gy: Math.round(ay), tx: 1, ty: 1, actor: a === s ? undefined : a });
`,
		`    for (const c of after.get(-1) ?? []) out.push(c.q);
    objects.forEach((o, i) => {
      out.push(o.q);
      for (const c of after.get(i) ?? []) out.push(c.q);
    });
`, `    const draw = ({ q, actor }) => {
      out.push(q);
      if (actor) this.actorRects.push([actor, q.x, q.y, q.x + q.w, q.y + q.h]);
    };
    after.get(-1)?.forEach(draw);
    objects.forEach((o, i) => {
      out.push(o.q);
      after.get(i)?.forEach(draw);
    });
`)
}
