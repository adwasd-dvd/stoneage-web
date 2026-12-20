# 验收人物单练 1–140 级

从 [#2560](https://github.com/adwasd-dvd/stoneage-web/issues/2560) 和 [#2564](https://github.com/adwasd-dvd/stoneage-web/issues/2564) 追溯至 [#2565](https://github.com/adwasd-dvd/stoneage-web/pull/2565)。主题提交 `d202cef8aa84` 和合入提交 `e87f0bf0cb9f` 对应同一棵树 `81236c7d9bfe`。该树的一次隔离实战记录从 1 级、100 石币开始，模拟 5,580,300 秒后人物 140 级，任务完成，胜 169,882 场，回诊 13,771 次。以上数字仅供复盘。新版本需独立验收，实服效果需另查。

## 如何复跑

从隔离工作树根目录运行。先按项目规定获取共享测试锁、核对空间，沿用共享 Go 缓存。设置 `STONEAGE_TEST_DATA` 指向完整游戏数据目录，`STONEAGE_FISHING_AREA_TEST_DATA` 指向渔村叠加数据目录。快速检查还需要 Node.js 和 `STONEAGE_TEST_CLIENT` 目录中的原版 v0.2.3 客户端。

| 命令 | 通过条件及范围 |
| --- | --- |
| `bash scripts/verify-character-140.sh quick` | 对齐辅助目录、17 段脚本和各级知识查询，检查真人回诊授权、居民保护、切区及客户端兼容。真人选区测试使用强化角色。 |
| `bash scripts/verify-character-140.sh origins` | 另三个出生地各自筹资、带羽毛出发、回渔村再出发。只覆盖接入渔村的过程。 |
| `bash scripts/verify-character-140.sh route` | 300 倍经验快速排查换区、战斗和收尾。经济与补给验收另跑下一项。 |
| `bash scripts/verify-character-140.sh career` | 正常 3 倍经验、战后发钱设置 100。新居民从渔村开始，人物达到 140、原任务完成且未解锁成人礼。 |

入口为 `fishing-training-140`。真人在渔村村长家设记录点后单人启动，可按预算授权回诊。未成人时，70–75 级的福尔德外野分段不可选，全自动可沿用已开放的练级区。居民还会检查危险记录、收益和补给。不要为跑通回放预置成人礼标记。

`server/internal/world/training_career_test.go` 用同一虚拟时钟推进世界与脚本。复盘时记录代码树、数据版本、倍率、起止等级、模拟用时、胜场、回诊和终态。若中途停止，对照最后一条 STEP 与 ZONE、KIT、EVENT，分别查选区保护、补给和战斗状态。脚本对缺测、跳过或普通倍率缺少起止证据返回失败。只发布脱敏汇总。
