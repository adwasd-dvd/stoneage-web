      const dx = wx + 276, dy = wy;
      const page = this.materialPage || 0;
      const th = page ? 6 : Math.ceil((st.detail.length * 21 + 50) / 48);
      ui.window(dx, dy, 5, th, "st-detail-wnd");
      this.rects.push([dx, dy, dx + 320, dy + th * 48]);
      if (ui.text(dx + 206, dy + 16, page ? "［返回资料］" : "［材料鉴定］", FONT.AQUA, "st-material")) {
        this.materialPage = page ? 0 : 1;
      }
      if (page) {
        ui.text(dx + 18, dy + 16, "材料鉴定熟度", FONT.YELLOW);
        const names = "石 木 骨 牙 皮 贝壳 壳 爪 花 叶 线 黏土 鳞 毒 石化 混乱 酒醉 睡眠 回复 复活 水晶 地 水 火 风".split(" ");
        let shown = 0;
        for (let i = 0; i < 16; i++) {
          const index = (page - 1) * 16 + i, value = st.materialExp?.[index] ?? 0;
          if (index >= names.length || value <= 0) continue;
          const left = dx + 24 + i % 4 * 72, top = dy + 54 + Math.floor(i / 4) * 48;
          ui.text(left, top, names[index], FONT.WHITE);
          ui.text(left, top + 18, Math.floor(value / 1000) + "%", FONT.AQUA);
          shown++;
        }
        if (!shown) ui.text(dx + 36, dy + 120, "本页暂无熟度，可通过合成积累。", FONT.WHITE);
        ui.text(dx + 24, dy + 248, "第 " + page + " / 2 页", FONT.YELLOW);
        if (ui.text(dx + 206, dy + 248, page === 1 ? "［下一页］" : "［上一页］", FONT.AQUA, "st-material-next")) {
          this.materialPage = 3 - page;
        }
      } else {
        ui.text(dx + 18, dy + 16, st.name + "　LV" + st.level, FONT.YELLOW);
        st.detail.forEach((l, i) => ui.text(dx + 18, dy + 40 + i * 21, l, i < 4 ? FONT.WHITE : FONT.AQUA));
      }
