# 140 级后独立验收成人礼、四洞与首次人物转生

关联 [#2570](https://github.com/adwasd-dvd/stoneage-web/issues/2570) 和 [#2571](https://github.com/adwasd-dvd/stoneage-web/pull/2571)。入口是 `scripts/verify-rebirth.sh`。加上 `quick` 参数检查 12 项指引、辅助与确认行为，不读写生涯存档。无参数时只运行 `TestMilestoneCareer` 的前三组，并要求两份起点各有三项通过记录。没有匹配测试、跳过或只跑一份都不能通过。第四组的 MM 培养、转宠和五转需要单独验收。

## 真人和居民的转生分流

完成四洞后，打开「四大精灵洞窟连做」查看下一步。只转人物时，把随身 79 级及以上的 MM 寄放，再选「漆黑洞穴连做」。精灵王对话前须复查会交出的宠物。若任何一只 MM 超过 79 级，先不要与精灵王对话，原生逻辑会清除超等级 MM。脚本不会替玩家寄宠或确认。

想先转宠时，可问居民“五转先转宠再转人吗”。本服转宠须核对成人礼、新藏和祖母领宠记录，材料选本人 79 级 MM，专训要求满石。选至少 80 级的目标宠，解除骑乘，核对名字再确认。交出 MM、目标宠回到 1 级后，再单独启动人物转生。五转需四只守护兽，宠位不足可分两次走漆黑。

在共享锁内进入 `server` 目录，运行 `go test -p 1 -parallel 1 -count=1 -run '^TestRebirthMilestone' ./internal/world`，可单独核对四洞结束后的选路、MM 风险提示、守护兽停点及居民问答。这组检查不执行真实转生。

## 从同一批起点重跑

在带有游戏数据的隔离工作树根目录运行，使用项目的共享测试锁、共享 Go 缓存及原有空间检查。需要 Bash、Python 3、GNU coreutils 和仓库要求的 Go 工具链。按对应版本准备以下输入，保留原有校验清单。

| 环境变量 | 用途 |
| --- | --- |
| `STONEAGE_MILESTONE_CONTROLS` | 只读目录，含 `baseline.json`、`checkpoint.json` 与覆盖两者的 `SHA256SUMS`。沿用 #2566 两份已核验的人宠同练合成存档。 |
| `STONEAGE_TEST_DATA` | 与本次代码配套的完整游戏数据目录。 |
| `STONEAGE_FISHING_AREA_TEST_DATA` | 已校验的渔村叠加数据目录。 |
| `STONEAGE_SCRIPT_TEST_DATA` | 此版居民任务脚本库文件。 |
| `STONEAGE_MILESTONE_OUTPUT` | 私有输出父目录，在仓库和基线目录之外。每次新建独立的 `issue-2570-rebirth-*` 子目录。 |

```bash
bash scripts/verify-rebirth.sh
```

两份起点来自同一个居民档位。每组重新读取对应原档，使用独立内存数据库。沿用同练结束时的模拟时钟，经验倍率 3，战后奖励设置 100。以事件发生为准，单组观察上限为 210000 个模拟秒。不要把第 3 组的一转 1 级结果覆盖回任一起点。复测时仍从只读原档重新派生。

## 核对证据

| 组 | 每份起点的独立目标 | 关键证据 |
| --- | --- | --- |
| 1 | 成人礼 | `adult.json` 完成事件 4，人物保持 140 级零转。 |
| 2 | 成人礼及四洞 | 四份 `cave-*.json` 分别记录 39、40、42、46，`four.json` 同时满足成人礼和四洞。 |
| 3 | 前两项目标及首次人物转生 | `guardian.json` 检查首转守护兽 693。`before.json` 仍有守护兽，人物在精灵王地图 32021。`after.json` 为同一人物，一转 1 级、经验 0，完成事件 48，原成人礼与四洞标志已清，守护兽减少一只。 |

完整的前三组共核对 38 份 JSON，包含六份逐字节比对过的 `origin.json`。角色转生会清除多个任务标志，核验四洞时应读转生前的存档。事件定义见 `server/internal/world/events.go`，重置与交宠规则见 `transmigration.go` 中的 `transFlags`、`transReset` 和 `transDelPets`。

仅复核已有封存时，设置同一 `STONEAGE_MILESTONE_CONTROLS`，将 `ARCHIVE` 指向含 `SHA256SUMS` 与 `saves/` 的封存目录。可复用同时含第四组的封存。此命令仅核对前三组的既有文件、摘要和状态，无法证明当前分支仍能跑通。

```bash
bash scripts/verify-rebirth.sh --check-snapshots "$ARCHIVE"
```

## 历史对照

代码 `04a84b8a6` 的隔离记录中，两份起点均通过前三组。第 3 组进入精灵王地图、完成转生分别在模拟第 43501、43545 秒和第 65150、65194 秒。具体耗时允许变化。该次第四组未通过。公开记录只保留提交、测试范围、通过数和阻断项。原始存档、清单与完整日志限本地保管。
