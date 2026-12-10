package main

// patchJointCombo teaches the shipped battle screen to play a multi-fighter
// combo (BATTLE_Combo's single "BY" block) as one rush: the members walk to
// the target side by side, strike in order and walk back together. Battle
// events of one combo share their "joint" number. A client that no longer
// matches keeps its one-by-one playback.
func patchJointCombo(battle []byte) []byte {
	return replaceClientScript(battle,
		`      let j = i;
      while (j < ev.length - 1 && ev[j].combo && ev[j + 1].actor === ev[i].actor) j++;`,
		`      let j = i;
      if (ev[i].joint > 0 && ev[i].kind === "attack") {
        // 合击（BATTLE_Combo 的 BY 段）：几个人一起冲到同一个目标面前，依次出手，再一起走回去
        while (j < ev.length - 1 && ev[j + 1].joint === ev[i].joint) j++;
        this.queue.push(...this.jointSteps(ev.slice(i, j + 1)));
        i = j;
        continue;
      }
      while (j < ev.length - 1 && ev[j].combo && ev[j + 1].actor === ev[i].actor) j++;`,
		`  /** 攻击（含连击、反击、守护）：`,
		`  /** 合击：参加的人并排一起走到目标面前，按出手顺序各打一下（伤害在最后一下结算），再一起走回原位 */
  jointSteps(group) {
    const t = this.fighters.get(group[0].target);
    const members = group.flatMap((e) => {
      const a = this.fighters.get(e.actor);
      return a && !a.gone ? [{ e, a }] : [];
    });
    if (!t || members.length === 0) return [];
    const n = members.length;
    const spot = (a, k) => {
      const dx = a.homeX - t.homeX, dy = a.homeY - t.homeY, len = Math.hypot(dx, dy) || 1;
      const ux = dx / len, uy = dy / len, side = (k - (n - 1) / 2) * 40;
      return [t.homeX + ux * 64 - uy * side, t.homeY + uy * 64 + ux * side];
    };
    const together = (list) => {
      const done = list.map(() => false);
      return (now) => {
        list.forEach((s, k) => { if (!done[k]) done[k] = s(now); });
        return done.every(Boolean);
      };
    };
    const steps = [this.waitStep(1, (now) => this.showSkill(group[0].skill, now))];
    steps.push(together(members.map(({ a }, k) => this.walkStep(a, () => spot(a, k)))));
    members.forEach(({ e, a }, k) => {
      // attackSteps 是 [提示, 走过去, 出手…, 走回去, 转身]；这里只取出手
      const one = this.attackSteps(a, [{ ...e, combo: k < n - 1 }]);
      steps.push(...one.slice(2, -2));
    });
    // 被反射或陷阱打倒的人自己被击退、走回、倒下（motion），不能用走路盖掉
    const back = (a) => {
      let walk = null;
      return (now) => {
        if (!walk) {
          if (a.dead || a.dying || a.motion) return true;
          walk = this.walkStep(a, () => [a.homeX, a.homeY]);
        }
        return walk(now);
      };
    };
    steps.push(together(members.map(({ a }) => back(a))));
    steps.push(this.waitStep(1, () => { for (const { a } of members) if (!a.dead && !a.motion) a.dir = a.homeDir(); }));
    return steps;
  }

  /** 攻击（含连击、反击、守护）：`)
}
