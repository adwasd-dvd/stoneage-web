// 宠物窗口一览页右边的"宠物管理"窗口（#623，本服新增，不是原版画面）。
//   管理窗口：每只宠物三行——名字与等级、"自动换宠"勾选（PetAutoSwap）、状态选择 战斗 / 乘骑 / 待机 / 休息、当前状态；
//     同一只宠物同时是战斗与乘骑时两个都亮，状态写"战斗+乘骑"。下面是仓库宠物（只读，PetDepot）。
//     从仓库取出宠物仍然要到仓库 NPC 处办理，这里不能取。
//   自动换宠的开关与触发线在辅助设置里（server/cmd/saserver/client_compat/assist.js 的"自动换宠"页，AssistConfig.petSwap*）。
// 状态怎么换、什么时候提示拒绝见 petstate.ts。

import type { DepotPet, PetInfo, S2CPets } from "./proto.gen.ts";
import { FONT, measure, type Ui } from "./ui.ts";
import { flagsLabel, petFlags, planChange, restNote, type PetTarget } from "./petstate.ts";

export interface ManageHost {
  ui: Ui;
  pets(): S2CPets | null;
  depot(): DepotPet[] | null;
  setState(slot: number, state: string): void;
  ride(slot: number): void;
  autoSwap(slot: number, allow: boolean): void;
  notice(text: string): void;
}

const X = 280, Y = 4, TW = 4;           // 管理窗口（和一览窗口并排，窗口宽 256）
const LINE = 17, ROW = LINE * 3 + 8;
const DEPOT_LINES = 6;

const TARGETS: [PetTarget, string][] = [["battle", "战斗"], ["ride", "乘骑"], ["standby", "待机"], ["rest", "休息"]];

export class PetManage {
  private waiting: S2CPets | null = null;
  private waitAt = 0;
  private host: ManageHost;
  constructor(host: ManageHost) { this.host = host; }

  /** 一览页每帧：画管理窗口，回传它占的矩形 */
  frame(rects: [number, number, number, number][]) {
    const ui = this.host.ui, pets = (this.host.pets()?.pets ?? []).filter((p) => p.slot >= 0).sort((a, b) => a.slot - b.slot);
    const battle = this.host.pets()?.battle ?? -1, ride = this.host.pets()?.ride ?? -1;
    if (this.waiting && (this.host.pets() !== this.waiting || performance.now() - this.waitAt > 3000)) this.waiting = null;
    const depot = this.host.depot();
    const depotLines = depot === null ? 1 : Math.min(depot.length, DEPOT_LINES) + (depot.length > DEPOT_LINES ? 1 : 0) || 1;
    const h = 30 + Math.max(1, pets.length) * ROW + 34 + depotLines * LINE + 14;
    const th = Math.ceil(h / 48);
    ui.window(X, Y, TW, th, "pet-manage");
    rects.push([X, Y, X + TW * 64, Y + th * 48]);
    const x = X + 18;
    let y = Y + 14;
    ui.text(x, y, "宠物管理", FONT.YELLOW);
    y += 24;
    if (pets.length === 0) { ui.text(x, y, "你没有宠物", FONT.GRAY); y += ROW; }
    const ctx = { pets, battle, ride };
    for (const p of pets) {
      const f = petFlags(p, battle, ride);
      const both = f.battle && f.ride;
      const nameColor = both ? FONT.GREEN : f.battle || f.ride ? FONT.YELLOW : f.standby ? FONT.AQUA : FONT.WHITE;
      ui.text(x, y, `${(p.freeName || p.name).slice(0, 8)}  Lv${p.level}`, nameColor);
      // 自动换宠勾选
      const on = !!p.autoSwap, box = `${on ? "■" : "□"}自动换宠`, bid = `pet-as${p.slot}`;
      if (ui.text(X + TW * 64 - 18 - measure(box), y, box, on ? FONT.GREEN : FONT.WHITE, bid)) this.host.autoSwap(p.slot, !on);
      if (ui.hovered(bid)) ui.bottomLine = "勾上后，辅助的自动换宠才会把这只宠物换上场；不勾就不会动它。";
      y += LINE;
      // 状态选择：当前成立的状态亮着（同时战斗与乘骑时两个都亮）
      let bx = x;
      for (const [t, label] of TARGETS) {
        const lit = t === "rest" ? !f.battle && !f.ride && !f.standby : t === "battle" ? f.battle : t === "ride" ? f.ride : f.standby;
        const id = `pet-st${p.slot}-${t}`, txt = lit ? `[${label}]` : ` ${label} `;
        const color = lit ? (both ? FONT.GREEN : FONT.YELLOW) : f.away || (p.egg && t !== "rest") ? FONT.GRAY : FONT.AQUA;
        if (ui.text(bx, y, txt, color, id) && !this.waiting) this.choose(p, t, ctx);
        bx += measure(txt) + 6;
      }
      y += LINE;
      ui.text(x, y, `状态：${flagsLabel(f)}　HP ${p.hp}/${p.maxHp}　忠诚 ${p.loyalty}`, both ? FONT.GREEN : FONT.GRAY);
      y += LINE + 8;
    }
    // 仓库（只读）
    y += 4;
    ui.box(X + 16, y - 4, X + TW * 64 - 16, y - 3, "rgba(255,255,255,0.3)", true);
    ui.text(x, y + 2, "仓库宠物（只能查看）", FONT.YELLOW);
    if (ui.hitBox(x, y + 2, X + TW * 64 - 18, y + 18, "pet-depot-tip", false)) ui.bottomLine = "取出宠物要到仓库 NPC 处办理，这里只能看。";
    y += 24;
    if (depot === null) ui.text(x, y, "读取中……", FONT.GRAY);
    else if (depot.length === 0) ui.text(x, y, "仓库里没有宠物", FONT.GRAY);
    else {
      depot.slice(0, DEPOT_LINES).forEach((d, i) => {
        const tag = d.kind === "pool" ? "店" : "库";
        ui.text(x, y + i * LINE, `${tag} Lv${String(d.level).padStart(3)} ${d.name.slice(0, 8)}`, FONT.WHITE);
        ui.text(X + TW * 64 - 18 - measure(`${d.hp}/${d.maxHp}`), y + i * LINE, `${d.hp}/${d.maxHp}`, FONT.GRAY);
      });
      if (depot.length > DEPOT_LINES) ui.text(x, y + DEPOT_LINES * LINE, `……共 ${depot.length} 只`, FONT.GRAY);
    }
  }

  private choose(p: PetInfo, target: PetTarget, ctx: { pets: PetInfo[]; battle: number; ride: number }) {
    const plan = planChange(p, target, ctx);
    if (plan.kind === "none") return;
    if (plan.kind === "notice") { this.host.notice(plan.text); return; }
    this.waiting = this.host.pets();
    this.waitAt = performance.now();
    if (plan.kind === "ride") this.host.ride(p.slot);
    else {
      const note = plan.state === "rest" ? restNote(p, ctx.battle, ctx.ride) : "";
      this.host.setState(p.slot, plan.state);
      if (note) this.host.notice(note);
    }
  }
}
