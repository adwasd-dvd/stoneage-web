package main

// Portal handling shared with client/src/field.ts and main.ts (#2735). A timed
// gate that is closed is ordinary ground in the original client (map.cpp
// _checkWarpEvent), so a walk that crosses it goes on to its goal. A finished
// or abandoned walk also has to forget its route, or the next click on the
// same tile is taken for one already walked. Generated clients have both.
func patchFieldGate(field []byte) []byte {
	return replaceClientScript(field,
		`export class Field {`, `export class Field {
  portalDir = -1;
  heldDir = -1;
  keyedOver = null;
  posCorrect(x, y, dir) {
    this.corrections++;
    const s = this.self;
    if (s && this.waitingWarp && s.x === x && s.y === y) {
      s.dir = dir;
    } else {
      s?.warpTo(x, y, dir);
      this.target = null;
    }
    if (!this.target) this.clearPath();
    this.portalDir = -1;
    this.waitingWarp = false;
  }
  clearPath() { this.path = []; this.pathGoal = ""; }`,
		`(m) => { this.corrections++; this.self?.warpTo(m.x, m.y, m.dir); this.target = null; this.waitingWarp = false; }`, `(m) => this.posCorrect(m.x, m.y, m.dir)`,
		`    this.target = null;
    this.waitingWarp = false;
    this.self?.warpTo(m.x, m.y, m.dir);`, `    this.target = null;
    this.clearPath();
    this.heldDir = this.portalDir; this.portalDir = -1;
    this.waitingWarp = false;
    this.self?.warpTo(m.x, m.y, m.dir);`,
		`    const s = this.self;
    if (!s || this.floor < 0 || this.waitingWarp || s.moving(now)) {`, `    if (this.wantDir !== this.portalDir) this.portalDir = -1;
    if (this.wantDir !== this.heldDir) this.heldDir = -1;
    const s = this.self;
    if (!s || this.floor < 0 || this.waitingWarp || s.moving(now)) {`,
		`    if (d >= 0) this.path = [];
`, `    if (d >= 0) { this.path = []; this.keyedOver = this.target; }
    if (!this.target) this.clearPath();
`,
		"      if (this.pathGoal !== `${this.target}`) {\n", "      if (this.pathGoal !== `${this.target}` || (this.keyedOver && this.keyedOver !== this.target)) {\n",
		`      d = this.path.shift() ?? -1;
`, `      this.keyedOver = null;
      d = this.path.shift() ?? -1;
`,
		`    if (d >= 0) {
      const nx = s.x + MOVE[d][0], ny = s.y + MOVE[d][1];
`, `    if (d >= 0 && d === this.heldDir && this.walk[(s.y + MOVE[d][1]) * this.width + s.x + MOVE[d][0]] === 3) d = -1;
    if (d >= 0) {
      this.heldDir = -1;
      const nx = s.x + MOVE[d][0], ny = s.y + MOVE[d][1];
`,
		`=== 3) { this.waitingWarp = true; this.wantDir = -1; this.target = null; }`, `=== 3) {
          this.portalDir = this.wantDir;
          this.waitingWarp = true; this.wantDir = -1;
        }`)
}

// patchFollowReset leaves hold-to-follow on a floor change, as resetMap does.
func patchFollowReset(main []byte) []byte {
	return replaceClientScript(main,
		`      if (!battle && !(screen instanceof FieldScreen)) app.go(new FieldScreen());
      chat(`, `      if (!battle && !(screen instanceof FieldScreen)) app.go(new FieldScreen());
      if (screen instanceof FieldScreen) screen.stopFollow();
      chat(`,
		`class FieldScreen                   {`, `class FieldScreen {
  stopFollow() { this.moveMode = false; mouse.downAt = performance.now(); }`)
}
