package main

// patchActorDepth draws a character standing on an object, in line with its
// anchor, before that object instead of behind it, as client/src/field.ts and
// the original client (map.cpp checkPrioPartsVsChar) do (#2762). It stops at
// the first object that covers the character and keeps the order of objects.
func patchActorDepth(field []byte) []byte {
	const rule = `(c.gx < o.gx || c.gy > o.gy)) slot = Math.max(slot, i);
      });
`
	const next = `      const list = after.get(slot);`
	return replaceClientScript(field, rule+next, rule+`      for (let i = slot + 1; i < objects.length; i++) {
        const o = objects[i];
        if (!overlap(o.q, c.q)) continue;
        if (!((c.gy === o.gy && c.gx < o.gx + o.tx) || (c.gx === o.gx && c.gy > o.gy - o.ty))) break;
        slot = i;
      }
`+next)
}
