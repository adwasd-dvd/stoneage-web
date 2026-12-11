// 宠物窗口一览页右边的"宠物管理"窗口与"自动换宠设定"窗口（#623，本服新增，不是原版画面）。
//   管理窗口：每只宠物三行——名字与等级、"自动换宠"勾选（PetAutoSwap）、状态选择 战斗 / 乘骑 / 待机 / 休息、当前状态；
//     同一只宠物同时是战斗与乘骑时两个都亮，状态写"战斗+乘骑"。下面是仓库宠物（只读，PetDepot）。
//     从仓库取出宠物仍然要到仓库 NPC 处办理，这里不能取。
//   设定窗口：自动换宠的开关与触发线，存在浏览器（sa.petswap.<角色名>），进游戏与修改时用 AssistConfig 送给服务端。
// 状态怎么换、什么时候提示拒绝见 petstate.ts。

import type { DepotPet, PetInfo, S2CPets } from "./proto.gen.ts";
import { FONT, measure, type Ui } from "./ui.ts";
import { flagsLabel, petFlags, planChange, restNote, savePetSwap, type PetSwapSettings, type PetTarget } from "./petstate.ts";

export interface ManageHost {
  ui: Ui;
  pets(): S2CPets | null;
  depot(): DepotPet[] | null;
  setState(slot: number, state: string): void;
  ride(slot: number): void;
  autoSwap(slot: number, allow: boolean): void;
  notice(text: string): void;
  name(): string;
  swap: PetSwapSettings;
  sendSwap(): void; // 把设定用 AssistConfig 送给服务端
}

const X = 280, Y = 4, TW = 4;           // 管理窗口（和一览窗口并排，窗口宽 256）
const SX = 540, SY = 100;                 // 设定窗口在管理窗口右边（上面是地图名与座标，下面是聊天栏，压在它们上面会被字盖住，#624）
const LINE = 17, ROW = LINE * 3 + 8;
const DEPOT_LINES = 6;

const TARGETS: [PetTarget, string][] = [["battle", "战斗"], ["ride", "乘骑"], ["standby", "待机"], ["rest", "休息"]];

export class PetManage {
  settingsOpen = false;
  private waiting: S2CPets | null = null;
  private waitAt = 0;
  private host: ManageHost;
  constructor(host: ManageHost) { this.host = host; }

  /** 一览页每帧：画管理窗口（和设定窗口），回传它们占的矩形 */
  frame(rects: [number, number, number, number][]) {
    this.manageWindow(rects);
    if (this.settingsOpen) this.settingsWindow(rects);
  }

  private manageWindow(rects: [number, number, number, number][]) {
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
    const sw = this.host.swap.enabled ? "自动换宠设定：开" : "自动换宠设定：关";
    if (ui.text(X + TW * 64 - 18 - measure(sw), y, sw, this.host.swap.enabled ? FONT.GREEN : FONT.AQUA, "pet-swap-set")) this.settingsOpen = !this.settingsOpen;
    if (ui.hovered("pet-swap-set")) ui.bottomLine = "自动换宠的触发条件（战斗外才换，只在勾了「自动换宠」的宠物里挑）。";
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

  // ---------------- 自动换宠设定 ----------------

  private settingsWindow(rects: [number, number, number, number][]) {
    const ui = this.host.ui, s = this.host.swap, tw = 4, th = 6;
    ui.window(SX, SY, tw, th, "pet-swap-wnd");
    rects.push([SX, SY, SX + tw * 64, SY + th * 48]);
    const x = SX + 18, vx = SX + 112;
    let y = SY + 14;
    ui.text(x, y, "自动换宠设定", FONT.YELLOW);
    if (ui.text(SX + tw * 64 - 18 - measure("关闭"), y, "关闭", FONT.AQUA, "pet-swap-close")) this.settingsOpen = false;
    y += 26;
    const change = () => { savePetSwap(this.host.name(), s); this.host.sendSwap(); };
    const row = (id: string, label: string, value: string, color: string, step: (d: number) => void, tip: string) => {
      ui.text(x, y, label, FONT.WHITE);
      if (ui.text(vx, y, "◀", FONT.AQUA, `${id}-p`)) { step(-1); change(); }
      if (ui.text(vx + 20, y, value, color, `${id}-v`)) { step(1); change(); }
      if (ui.text(vx + 20 + Math.max(measure(value), 70) + 6, y, "▶", FONT.AQUA, `${id}-n`)) { step(1); change(); }
      if (ui.hovered(`${id}-v`) || ui.hovered(`${id}-p`) || ui.hovered(`${id}-n`)) ui.bottomLine = tip;
      y += 25;
    };
    const wrap = (v: number, d: number, lo: number, hi: number, st: number) => { const n = v + d * st; return n < lo ? hi : n > hi ? lo : n; };
    row("sw-on", "自动换宠", s.enabled ? "开启" : "关闭", s.enabled ? FONT.GREEN : FONT.WHITE, () => { s.enabled = !s.enabled; }, "只在战斗外换，等于你战后自己打开宠物窗口换宠。");
    row("sw-hp", "HP 低于", s.hp ? `${s.hp}％` : "不看", FONT.YELLOW, (d) => { s.hp = wrap(s.hp, d, 0, 95, 5); }, "出战宠物 HP 低于这个比例就换一只状态好的；换上的要比这条线高 20 个百分点。");
    row("sw-lo", "忠诚低于", s.loyalty ? `${s.loyalty}` : "不看", FONT.YELLOW, (d) => { s.loyalty = wrap(s.loyalty, d, 0, 100, 5); }, "出战宠物忠诚度低于这个值就换；换上的要高 10 点。");
    row("sw-down", "倒下就换", s.down ? "开启" : "关闭", s.down ? FONT.GREEN : FONT.WHITE, () => { s.down = !s.down; }, "出战宠物上一场倒下了，下一场前换一只能战斗的。");
    row("sw-ride", "动骑乘宠", s.ride ? "允许" : "不动", s.ride ? FONT.GREEN : FONT.WHITE, () => { s.ride = !s.ride; }, "允许：必要时让骑乘的宠物下来去战斗，或在它同时出战时换掉战斗那一份。默认不动骑乘的宠物。");
    row("sw-ord", "挑选顺序", s.byOrder ? "按格位 1→5" : "等级+HP+忠诚", FONT.YELLOW, () => { s.byOrder = !s.byOrder; }, "只从勾了「自动换宠」的宠物里挑。");
    ui.text(x, y + 2, "只会在战斗外、冷却 1 分钟后换宠。", FONT.GRAY);
  }
}
