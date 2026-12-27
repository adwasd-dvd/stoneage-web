package main

// patchActorDepth draws a character standing on an object, in line with its
// anchor, before that object instead of behind it, as client/src/field.ts and
// the original client (map.cpp checkPrioPartsVsChar) do (#2762).
func patchActorDepth(field []byte) []byte {
	return replaceClientScript(field,
		`(c.gx < o.gx || c.gy > o.gy)) slot`,
		`(c.gx < o.gx || c.gy > o.gy ||
          (c.gy === o.gy && c.gx < o.gx + o.tx) || (c.gx === o.gx && c.gy > o.gy - o.ty))) slot`)
}
