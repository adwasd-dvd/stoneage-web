// Map geometry lives in IndexedDB. The exploration bitmap lives separately in
// localStorage and may be missing even when the current viewport is cached.
import { Field as UpstreamField } from "./field-upstream.js";
import { ANIM, findAction } from "./assets.js";
export * from "./field-upstream.js";

const VIEW_RADIUS = 15; // Matches the shipped client's visible-map request.

// Riding images the server can send (gamedata familyridefunction.lua). An id
// outside these ranges keeps the shipped behaviour.
const RIDES = [
  [100424, 100425], [100444, 100444], [101000, 101119], [101179, 101179],
  [101305, 101400], [101965, 101986], [101988, 101989], [103262, 103273],
  [104053, 104064], [104077, 104088], [104156, 104179], [104204, 104215],
  [105957, 105961], [105963, 105969], [105971, 105975], [105977, 105978],
  [105999, 105999],
];
const ANIMATED = 100000; // Below this a sprite is a still map image (pattern.cpp SPRSTART).
const isRide = sprite => RIDES.some(([from, to]) => sprite >= from && sprite <= to);

export class Field extends UpstreamField {
  markedView = "";
  bodies = new Map(); // id -> last body drawn for someone who is still in view

  constructor(assets, net) {
    super(assets, net);
    this.resetMapEffect();
    net.on("MapEffect", (m) => {
      if ((m.floor ?? 0) !== this.floor) return;
      if (!m.effect) this.resetMapEffect();
      else if (m.effect & 8) this.fallingAnimation = m.animation ?? 0;
    });
    net.on("BattleStart", () => this.resetMapEffect());
    this.legacyBlockingGround = this.blockingGround === undefined ? new Map() : null;
    net.on("Self", () => this.bodies.clear());
    net.on("ObjDisappear", ({ ids }) => { for (const id of ids) this.bodies.delete(id); });
    net.on("ObjAppear", ({ objs }) => {
      for (const obj of objs) {
        // A level-up resends the same player; anyone else starts without a body.
        const body = this.bodies.get(obj.id);
        if (body && (body.name !== obj.name || body.kind !== obj.kind)) this.bodies.delete(obj.id);
        const actor = this.actors.get(obj.id);
        if (actor) actor.transport = !!obj.transport;
        if (!this.legacyBlockingGround) continue;
        if (obj.blocksWalk) {
          this.legacyBlockingGround.set(obj.id, obj.y * this.width + obj.x);
          this.pathGoal = "";
        } else if (this.legacyBlockingGround.delete(obj.id)) {
          this.pathGoal = "";
        }
      }
    });
    if (this.legacyBlockingGround) {
      net.on("ObjDisappear", ({ ids }) => {
        for (const id of ids) {
          if (this.legacyBlockingGround.delete(id)) this.pathGoal = "";
        }
      });
    }
  }

  enterFloor(message) {
    this.resetMapEffect();
    this.bodies.clear();
    this.legacyBlockingGround?.clear();
    // Apply the landing before asking for missing cells, including when
    // returning to an already restored floor at a different entrance.
    this.landing = message.landing;
    try {
      super.enterFloor(message);
    } finally {
      this.landing = null;
    }
  }

  // Preserve the shipped bit order and localStorage key. Pack eight cells
  // at a time instead of building a large string one character at a time.
  saveSeen() {
    if (!this.seenDirty || this.floor < 0) return;
    const seen = this.seen;
    const bytes = new Uint8Array(Math.ceil(seen.length / 8));
    for (let i = 0, k = 0; i < seen.length; i += 8, k++) {
      bytes[k] = seen[i] | seen[i+1] << 1 | seen[i+2] << 2 | seen[i+3] << 3 |
        seen[i+4] << 4 | seen[i+5] << 5 | seen[i+6] << 6 | seen[i+7] << 7;
    }
    try {
      let encoded;
      if (bytes.toBase64) encoded = bytes.toBase64();
      else {
        let raw = "";
        for (let i = 0; i < bytes.length; i += 8192) {
          raw += String.fromCharCode(...bytes.subarray(i, i + 8192));
        }
        encoded = btoa(raw);
      }
      localStorage.setItem(this.seenKey(), encoded);
    } catch { /* Storage unavailable, as in the shipped client. */ }
    this.seenDirty = false;
  }

  resetMapEffect() {
    this.fallingAnimation = 0;
    this.fallingSprites = [];
    this.lastSpawn = this.lastEffectFrame = null;
  }

  // Upstream scans a square larger than the screen. Check actual sprite
  // bounds so tall buildings can still draw with their anchor off screen.
  mapQuad(number, x, y) {
    const a = this.assets;
    if (!a.lazy && !a.index) return super.mapQuad(number, x, y);
    const id = a.tile(number);
    if (id === undefined) return null;
    if (a.lazy) a.mapPriority = 1;
    try {
      const e = a.image(id);
      if (!e || e.page < 0) return null;
      const left = Math.round(x + e.ox), top = Math.round(y + e.oy);
      if (left >= this.screenW || top >= this.screenH || left + e.w <= 0 || top + e.h <= 0) {
        // Only remember one nearby, missing page for this frame. Never
        // build a speculative backlog when the player moves or changes maps.
        if (!this.nearby && left < this.screenW + 128 && top < this.screenH + 128 &&
            left + e.w > -128 && top + e.h > -128 && !a.pages.has(e.set + "/" + e.page)) {
          this.nearby = e;
        }
        return null;
      }
      if (a.lazy && Math.abs(x - this.screenW / 2) <= 96 && Math.abs(y - this.screenH / 2) <= 96) a.mapPriority = 0;
      return super.imageQuad(id, x, y);
    } finally {
      a.mapPriority = undefined;
    }
  }

  // Whether nothing the actor's current direction and action needs is still on
  // its way. Asks for every missing page of that action, and of no other.
  bodyReady(actor, sprite, walking) {
    if (sprite < ANIMATED) return true;
    const a = this.assets, def = a.anim(sprite);
    if (!def) return !!a.index; // a full index lists every animation there is
    const act = findAction(def, actor.dir, walking ? ANIM.WALK : actor.act >= 0 ? actor.act : ANIM.STAND);
    let ready = true;
    for (const [image] of act?.frames ?? []) {
      if (image < 0) continue;
      const e = a.image(image);
      if (!e) ready &&= !!(a.index || a.chunks.get(image >>> a.manifest.chunkShift));
      else if (e.page >= 0 && !a.page(e.set, e.page)) ready = false;
    }
    return ready;
  }

  // Riding art comes in several pages. Until the whole action can be drawn the
  // rider keeps the last body, so the picture and its click box never vanish
  // or alternate between two bodies (#2778).
  bodyFrame(actor, now, walking) {
    const drawAs = sprite => {
      const own = actor.sprite;
      actor.sprite = sprite;
      try {
        return Object.getPrototypeOf(actor).frameOf.call(actor, this.assets, now, walking);
      } finally {
        actor.sprite = own;
      }
    };
    const drawable = frame => {
      const e = frame && this.assets.image(frame[0]);
      return !!e && e.page >= 0 && !!this.assets.page(e.set, e.page);
    };
    const last = this.bodies.get(actor.id), riding = isRide(actor.sprite);
    if (last && riding && !this.bodyReady(actor, actor.sprite, walking)) {
      if (last.sprite !== actor.sprite && this.bodyReady(actor, last.sprite, walking)) {
        const frame = drawAs(last.sprite);
        if (drawable(frame)) last.frame = frame;
      }
      return last.frame;
    }
    const frame = drawAs(actor.sprite);
    if (drawable(frame)) this.bodies.set(actor.id, { name: actor.name, kind: actor.kind, sprite: actor.sprite, frame });
    else if (last && last.sprite !== actor.sprite) this.bodies.delete(actor.id);
    return frame;
  }

  // map.cpp mapEffectHalloweenProc / mapEffectDirHosei. Switching EF
  // changes new spawns only. Existing sprites finish their own animation.
  build(now, width, height, labels) {
    this.screenW = width;
    this.screenH = height;
    this.nearby = null;
    for (const actor of [this.self, ...this.actors.values()]) {
      if ((actor?.kind === "player" || actor?.kind === "npc") && !Object.hasOwn(actor, "frameOf")) {
        actor.frameOf = (assets, at, walking) => this.bodyFrame(actor, at, walking);
      }
    }
    const out = super.build(now, width, height, labels);
    if (this.nearby && !this.assets.pending && now >= (this.nextWarm ?? 0)) {
      this.assets.page(this.nearby.set, this.nearby.page);
      this.nextWarm = now + 1500;
    }
    if (!this.self || (!this.fallingAnimation && !this.fallingSprites.length)) return out;
    const dt = Math.max(0, now - (this.lastEffectFrame ?? now)) * 60 / 1000;
    this.lastEffectFrame = now;
    const dir = this.self.moving(now) ? this.self.dir : -1;
    const mx = [0, 1, 2, 1, 0, -1, -2, -1][dir] ?? 0;
    const my = [-2, -1, 0, 1, 2, 1, 0, -1][dir] ?? 0;
    if (this.fallingAnimation && (this.lastSpawn === null || now - this.lastSpawn >= 100)) {
      const fast = Math.random() < 0.5;
      this.fallingSprites.push({
        animation: this.fallingAnimation, born: now,
        x: Math.floor(Math.random() * (width + 300)) - 200, y: 0,
        dx: fast ? 1 : Math.floor(Math.random() * 2),
        dy: (fast ? 4 : 3) + Math.floor(Math.random() * 2),
      });
      this.lastSpawn = now;
    }
    this.fallingSprites = this.fallingSprites.filter(p => {
      const steps = p.born === now ? 0 : dt;
      p.x += (p.dx + mx) * steps;
      p.y += (p.dy + my) * steps;
      if (p.y >= height || p.x >= width + 100) return false;
      const act = this.assets.anim(p.animation)?.actions[0];
      if (act?.frames.length) {
        const frame = Math.floor((now - p.born) * 60 / (1000 * Math.max(1, act.ticks)));
        const [img, fx, fy] = act.frames[frame % act.frames.length];
        const q = this.imageQuad(img, p.x + fx, p.y + fy);
        if (q) out.push(q);
      }
      return true;
    });
    return out;
  }

  canEnter(x, y) {
    if (!super.canEnter(x, y)) return false;
    const tile = y * this.width + x;
    for (const blocked of this.legacyBlockingGround?.values() ?? []) {
      if (blocked === tile) return false;
    }
    return true;
  }

  update(now) {
    if (!this.followSteps.length || this.follower) return super.update(now);
    // A native task can send the same server-owned movement used by party followers.
    this.follower = true;
    try {
      return super.update(now);
    } finally {
      this.follower = false;
    }
  }

  requestView() {
    if (this.landing) {
      const m = this.landing;
      this.landing = null;
      // Zero coordinates are omitted on the wire. Older v0.2.3 protocol
      // tables do not know this optional field and cannot fill them in.
      this.mapData({ ...m, x1: m.x1 ?? 0, y1: m.y1 ?? 0, floor: this.floor, ver: this.mapVer });
    }
    super.requestView();
    if (!this.self || this.floor < 0) return;
    const { x, y } = this.self;
    const view = `${this.floor},${x},${y},${this.mapVersion}`;
    if (view === this.markedView) return;
    this.markedView = view;
    let changed = false;
    for (let row = Math.max(0, y - VIEW_RADIUS); row <= Math.min(this.height - 1, y + VIEW_RADIUS); row++) {
      for (let col = Math.max(0, x - VIEW_RADIUS); col <= Math.min(this.width - 1, x + VIEW_RADIUS); col++) {
        const index = row * this.width + col;
        if (this.walk[index] && !this.seen[index]) {
          this.seen[index] = 1;
          changed = true;
        }
      }
    }
    if (changed) {
      this.seenDirty = true;
      this.seenVersion++;
    }
  }
}
