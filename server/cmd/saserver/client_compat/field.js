// Map geometry lives in IndexedDB. The exploration bitmap lives separately in
// localStorage and may be missing even when the current viewport is cached.
import { Field as UpstreamField } from "./field-upstream.js";
export * from "./field-upstream.js";

const VIEW_RADIUS = 15; // Matches the shipped client's visible-map request.

export class Field extends UpstreamField {
  markedView = "";

  constructor(assets, net) {
    super(assets, net);
    this.legacyBlockingGround = this.blockingGround === undefined ? new Map() : null;
    net.on("ObjAppear", ({ objs }) => {
      for (const obj of objs) {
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
    this.legacyBlockingGround?.clear();
    return super.enterFloor(message);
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
