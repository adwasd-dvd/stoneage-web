package world

import "strings"

// petSprite keeps the original saved sprite for trading and persistence.
// Only use the new appearance when this server's template has actually
// switched to the blue dog art. 104104 is a rider frame in that set.
func (w *World) petSprite(p *Pet) int {
	if p.TempNo == 1421 && p.Sprite == 104104 && w.game.Battle != nil {
		if def := w.game.Battle.Temps[p.TempNo]; def != nil && def.Image == 104052 {
			return def.Image
		}
	}
	return p.Sprite
}

// Family snapshots store only "sprite atk def agi", without a template ID.
// 104104 belonged only to template 1421 in the previous table. Never remap
// it in a data set that still uses it as a pet. Do not rewrite the snapshot.
func (w *World) familyGuardDisplay(fm *family) string {
	suffix, ok := strings.CutPrefix(fm.PetAttr, "104104 ")
	if !ok || w.game.Battle == nil {
		return fm.PetAttr
	}
	def := w.game.Battle.Temps[1421]
	if def == nil || def.Image != 104052 {
		return fm.PetAttr
	}
	for _, other := range w.game.Battle.Temps {
		if other != nil && other.Image == 104104 {
			return fm.PetAttr
		}
	}
	return "104052 " + suffix
}
