package main

// The shipped client uses lower caps than FAMILY_Bank. Patch both modules
// together so the bank can always read the character's rebirth count.
func patchFamilyBank(family, menus []byte) ([]byte, []byte) {
	patchedMenus := replaceClientScript(menus, `gold: () => this.items.inv.gold, walking: () => host.walking(),`, `gold: () => this.items.inv.gold, trans: () => host.status?.trans ?? 0, walking: () => host.walking(),`)
	patchedFamily := replaceClientScript(family,
		`MAX_FMBANKGOLD = 100_000_000, MAX_BANKGOLD = 10_000_000;`, `MAX_FMBANKGOLD = 1_000_000_000, MAX_BANKGOLD = 100_000_000;`,
		`this.show("bank"); this.cash = this.host.gold();`, `this.show("bank"); this.cash = this.openingGold = this.host.gold();`,
		`this.show("tax"); this.cash = this.host.gold();`, `this.show("tax"); this.cash = this.openingGold = this.host.gold();`,
		`    if (this.host.walking()) { this.close(); return; }`, ``,
		`    if (esc && this.view !== "leaderA") { this.close(); return; }`, `    if (esc && this.view !== "leaderA") { this.close(); return; }
    if (this.view === "bank" || this.view === "tax") {
      if (this.host.walking()) { this.close(); return; }
      if (this.host.gold() !== this.openingGold) {
        this.close();
        this.host.chat("随身石币已变化，请重新办理存取款。", FONT.WHITE);
        return;
      }
    }`,
		`  /** 按住上下钮`, `  // CHAR_getMaxHaveGold, same limits as world.maxGold.
  cashRoom() {
    const cap = [1_000_000, 2_000_000, 5_000_000, 10_000_000, 50_000_000][this.host.trans()] ?? 100_000_000;
    return Math.max(0, cap - this.cash);
  }

  /** 按住上下钮`,
		`Math.min(up, this.bank)`, `Math.min(up, this.bank, this.cashRoom())`,
		`Math.min(up, this.cash, MAX_FMBANKGOLD - this.bank)`, `Math.min(up, this.cash, Math.max(0, MAX_FMBANKGOLD - this.bank))`,
		`Math.min(down, this.bank)`, `Math.min(down, this.bank, this.cashRoom())`,
		`Math.min(down, this.cash, MAX_BANKGOLD - this.bank)`, `Math.min(down, this.cash, Math.max(0, MAX_BANKGOLD - this.bank))`,
		`const gold = this.host.gold();`, `const gold = this.openingGold;`,
		`this.host.gold() - this.cash`, `this.openingGold - this.cash`,
	)
	if patchedFamily == nil || patchedMenus == nil {
		return family, menus
	}
	return patchedFamily, patchedMenus
}
