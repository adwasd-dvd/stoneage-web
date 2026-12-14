package world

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
