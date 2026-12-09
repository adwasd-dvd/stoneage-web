package world

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// PetTemplateSkillsMarker 记录 #581 的存量宠物补技能已经做过（kv 值为 "1"）。
const PetTemplateSkillsMarker = "petTemplateSkills581"

// petTemplateSkillsAdded 是 #581 给各模板新增的预设技能（v0.2.3 原始 enemybase1.txt 与修正后的差集，
// TestPetTemplateSkillsAddedMatchesData 核对）。
var petTemplateSkillsAdded = map[int][]int{
	// 缺防御的野生、赠送宠（阿哥亚连攻击也缺）
	1: {2}, 3: {2}, 4: {2}, 6: {2}, 11: {2}, 13: {2}, 14: {2}, 15: {2}, 22: {2}, 24: {2}, 61: {1, 2}, 97: {2},
	221: {2}, 222: {2}, 223: {2}, 224: {2}, 291: {2}, 292: {2}, 293: {2}, 294: {2}, 558: {2}, 586: {2}, 587: {2}, 590: {2},
	716: {2}, 717: {2}, 825: {2}, 826: {2}, 827: {2}, 828: {2}, 1227: {2}, 1228: {2}, 1229: {2}, 1230: {2}, 3002: {2},
	// 原本技能全空的 1190–1209
	1190: {1, 2, 609, 610, 611}, 1191: {1, 2, 609, 610, 611}, 1192: {1, 2, 609, 610, 611}, 1193: {1, 2, 609, 610, 611},
	1194: {1, 2}, 1195: {1, 2}, 1196: {1, 2}, 1197: {1, 2}, 1198: {1, 2}, 1199: {1, 2}, 1200: {1, 2}, 1201: {1, 2},
	1202: {1, 2}, 1203: {1, 2}, 1204: {1, 2}, 1205: {1, 2}, 1206: {1, 2}, 1207: {1, 2}, 1208: {1, 2}, 1209: {1, 2},
	// 补回的专属技能
	123: {646}, 124: {646}, 918: {506}, 985: {601}, 986: {603}, 1047: {602}, 1048: {604},
	1180: {637}, 1181: {637}, 1221: {618}, 1222: {618},
	35: {828}, 36: {828}, 37: {828}, 38: {828}, 1189: {829},
}

// PetSkillMigration 是迁移的汇总数（只有总数，不记个别角色）。
type PetSkillMigration struct {
	Players, Residents, Retired, Depots int // 读到的宠物栏 / 仓库
	Pets                                int // 看过的宠物
	Changed                             int // 补了技能的宠物
	Skills                              int // 补上的技能数
	NoRoom                              int // 技能栏满了、没能补上的技能数
	Skipped                             int // 读不懂、原样保留的资料
}

// addTemplateSkills 把模板新增、宠物身上还没有的技能放进宠物技能栏数以内最前面的空格；
// 不覆盖、不调换原有技能。回传补上的数目与放不下的数目。
func addTemplateSkills(p *Pet) (added, noRoom int) {
	if p == nil {
		return 0, 0
	}
	limit := min(max(p.Slot, 0), len(p.Skills))
	for _, s := range petTemplateSkillsAdded[p.TempNo] {
		if slices.Contains(p.Skills[:], s) {
			continue
		}
		i := slices.Index(p.Skills[:limit], -1)
		if i < 0 {
			noRoom++
			continue
		}
		p.Skills[i] = s
		added++
	}
	return added, noRoom
}

func (m *PetSkillMigration) pets(pets []*Pet) bool {
	changed := false
	for _, p := range pets {
		if p == nil {
			continue
		}
		m.Pets++
		added, noRoom := addTemplateSkills(p)
		m.Skills += added
		m.NoRoom += noRoom
		if added > 0 {
			m.Changed++
			changed = true
		}
	}
	return changed
}

// bag 迁移一份宠物栏（宠物栏 5 格与寄放的宠物）；读不懂的原样保留。
func (m *PetSkillMigration) bag(raw string) (string, bool) {
	if raw == "" {
		return raw, false
	}
	var b petBag
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		m.Skipped++
		return raw, false
	}
	if !m.pets(append(b.Pets[:], b.Pool...)) {
		return raw, false
	}
	return b.String(), true
}

// profile 迁移居民存档（kv 里的 JSON）的 Pets 栏；其余栏位原样保留。
func (m *PetSkillMigration) profile(raw string) (string, bool) {
	var prof map[string]json.RawMessage
	var pets string
	if json.Unmarshal([]byte(raw), &prof) != nil || prof["Pets"] == nil || json.Unmarshal(prof["Pets"], &pets) != nil {
		m.Skipped++
		return raw, false
	}
	next, changed := m.bag(pets)
	if !changed {
		return raw, false
	}
	prof["Pets"], _ = json.Marshal(next)
	out, err := json.Marshal(prof)
	if err != nil {
		m.Skipped++
		return raw, false
	}
	return string(out), true
}

// depot 迁移账号的宠物仓库（[]*Pet）。
func (m *PetSkillMigration) depot(raw string) (string, bool) {
	var pets []*Pet
	if raw == "" {
		return raw, false
	}
	if err := json.Unmarshal([]byte(raw), &pets); err != nil {
		m.Skipped++
		return raw, false
	}
	if !m.pets(pets) {
		return raw, false
	}
	out, _ := json.Marshal(pets)
	return string(out), true
}

// petTemplateSkillDefs 是 #581 新加进 petskill2.txt 的技能（参考包的 577 剧毒、650 狂猫乱抓改）。
var petTemplateSkillDefs = map[int]struct{ name, fn string }{
	828: {"剧毒", "PETSKILL_Deeppoison"},
	829: {"狂猫乱抓改", "PETSKILL_BattleModel"},
}

// ErrPetSkillDataMismatch 表示运行时读到的数据不是 #581 修正后的版本，迁移拒绝执行。
var ErrPetSkillDataMismatch = errors.New("运行时数据与 #581 迁移表不符")

// CheckPetTemplateSkillData 核对运行时读到的模板与技能定义：迁移表里每个模板都已带上新增的技能，
// 这些技能都有定义，828、829 是预期的技能。不符时回 ErrPetSkillDataMismatch 并说明原因。
func CheckPetTemplateSkillData(bd *data.BattleData) error {
	if bd == nil {
		return fmt.Errorf("%w：没有战斗数据", ErrPetSkillDataMismatch)
	}
	var problems []string
	for id, skills := range petTemplateSkillsAdded {
		t := bd.Temps[id]
		if t == nil {
			problems = append(problems, fmt.Sprintf("模板 %d 不存在", id))
			continue
		}
		for _, s := range skills {
			if !slices.Contains(t.Skills[:], s) {
				problems = append(problems, fmt.Sprintf("模板 %d 没有技能 %d", id, s))
			}
			if bd.Skills[s] == nil {
				problems = append(problems, fmt.Sprintf("技能 %d 没有定义", s))
			}
		}
	}
	for id, want := range petTemplateSkillDefs {
		if s := bd.Skills[id]; s != nil && (strings.TrimSpace(s.Name) != want.name || s.Func != want.fn) {
			problems = append(problems, fmt.Sprintf("技能 %d 是 %s（%s），应为 %s（%s）", id, strings.TrimSpace(s.Name), s.Func, want.name, want.fn))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	problems = slices.Compact(problems)
	n := len(problems)
	if n > 5 {
		problems = append(problems[:5], fmt.Sprintf("等共 %d 项", n))
	}
	return fmt.Errorf("%w：%s", ErrPetSkillDataMismatch, strings.Join(problems, "；"))
}

// MigratePetTemplateSkills 给已经在玩家、居民（在职与退休）手里和仓库里的宠物补上 #581 模板新增的技能。
// 先用 CheckPetTemplateSkillData 核对运行时数据，不符就拒绝（不备份、不写标记）。
// 只做一次（kv PetTemplateSkillsMarker）；有要改的资料时先把数据库备份成 backupPath，再在同一个交易里写回。
// 开机时由设定 migratePetTemplateSkills 打开（默认关闭）。
func MigratePetTemplateSkills(ctx context.Context, db store.Store, bd *data.BattleData, backupPath string, log *slog.Logger) (PetSkillMigration, error) {
	var m PetSkillMigration
	if v, err := db.GetKV(ctx, PetTemplateSkillsMarker); err != nil {
		return m, err
	} else if v != "" {
		log.Info("存量宠物补模板技能（#581）已做过，略过")
		return m, nil
	}
	if err := CheckPetTemplateSkillData(bd); err != nil {
		return m, err
	}
	chars, err := db.AllCharacters(ctx)
	if err != nil {
		return m, err
	}
	charPets := map[int64]string{}
	for _, c := range chars {
		m.Players++
		if pets, changed := m.bag(c.Pets); changed {
			charPets[c.ID] = pets
		}
	}
	kv := map[string]string{}
	for _, src := range []struct {
		prefix string
		count  *int
		fix    func(string) (string, bool)
	}{
		{"ai-player:v1:", &m.Residents, m.profile},
		{"retired-resident:", &m.Retired, m.profile},
		{"pet-depot:", &m.Depots, m.depot},
	} {
		rows, err := db.KVWithPrefix(ctx, src.prefix)
		if err != nil {
			return m, err
		}
		for k, v := range rows {
			*src.count++
			if next, changed := src.fix(v); changed {
				kv[k] = next
			}
		}
	}
	attrs := []any{"players", m.Players, "residents", m.Residents, "retired", m.Retired, "depots", m.Depots,
		"pets", m.Pets, "changedPets", m.Changed, "skillsAdded", m.Skills, "noRoom", m.NoRoom, "skipped", m.Skipped}
	if len(charPets)+len(kv) > 0 {
		if strings.TrimSpace(backupPath) == "" {
			return m, fmt.Errorf("存量宠物补模板技能需要备份路径")
		}
		if err := db.BackupTo(ctx, backupPath); err != nil {
			return m, fmt.Errorf("备份数据库：%w", err)
		}
		attrs = append(attrs, "backup", backupPath)
	}
	if err := db.CommitPetBags(ctx, charPets, kv, PetTemplateSkillsMarker, "1"); err != nil {
		return m, err
	}
	log.Info("存量宠物已补模板技能（#581）", attrs...)
	return m, nil
}
