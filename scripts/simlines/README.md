# 虚拟时钟测试线

让隔离执行器按固定线名跑长程模拟，并交回能核对的回执（#2700）。用例都是仓库已有的，没有新增玩法或放宽断言。`scripts/verify-*.sh` 照旧可用。

| 线名 | 用例 | 经验倍率 | 说明 |
| --- | --- | --- | --- |
| `origins` | `TestTrainingOrigins` | 3 | 另三个出生地筹资并接入渔村 |
| `route` | `TestAcceleratedTrainingRoute` | 300 | 快速走完整条练级路线，不能用来判断经济 |
| `dual-fast` | `TestAcceleratedDualPetTraining` | 300 | 双宠练级三组 |
| `trio-open` | `TestTrioOpening` | 3 | 新居民自主启动人宠同练至 25 级 |
| `career` | `TestPureTrainingCareer` | 3 | 1 级到 140 级 |

“超高速”指虚拟时钟：世界、战斗和脚本按同一时钟推进，不等真实时间。它不等于实服验收。

## 运行

```sh
python3 scripts/simlines/simlines.py run origins route --sha 完整SHA --out 新目录 --slots-held 1
python3 scripts/simlines/simlines.py summarize test.json
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts/simlines -v
```

- 需要 `STONEAGE_TEST_DATA` 和 `STONEAGE_FISHING_AREA_TEST_DATA`，以及 PATH 里的 Go。
- 只编译一次（`-p 1`），各线共用这个程序，各用自己的目录和内存数据库。
- 退出码 0 通过，1 用例失败，2 证据不足或未执行。跳过、缺子用例、日志截断、日志转换失败都算证据不足。
- 定向线实际出现的用例须与上表目录完全一致，多一组、少一组、重复或混入别的用例都算证据不足，多出的组自带证据也不行。`summarize` 不套用这份目录。
- `status` 为 `blocked` 表示运行前就停下：`stage` 是阶段（`arguments`、`commit`、`output`、`data`、`build`、`summarize`、`start`），`reason` 是原因，`executed` 为 `false`。编译失败是 `invalid`，`executed` 同样为 `false`。
- `executed` 按测试进程的实际启动记：`true` 有进程启动过，`false` 一个也没启动（包括只编译完），`null` 查不清。它不表示用例跑完。
- 编译成功后，`lines` 列出请求的每条线，各有自己的 `status`、`executed` 和 `stage`（`start` 未启动、`run` 运行中出错、`report` 跑完但判读出错、`done` 判读完）。一条线出错时，其他线照跑，已有结果保留，但总状态是 `invalid`，退出码 2。在编译前或编译时停下的，`lines` 为空。
- 新输出目录建成后的结局都写进 `summary.json`。磁盘写不进去时状态改为 `invalid`，已有结果仍从标准输出交回。建成前被拒就不创建、不覆盖任何文件。两种情况标准输出都有一行 JSON，不含路径和请求原文。
- 多组的线逐组核对：每个子用例都要有自己的开始输出、终点输出和虚拟秒数，不能互相顶替。
- 人宠同练的终点取最后一对同一时刻的人物和宠物进度，三者都达标且任务仍在运行才算。
- 跳过原因取 SKIP 前最后一条用例日志，`at` 是它的文件和行号；没有日志或中间夹了其他输出时写“未知”。用例若先写日志再 `SkipNow`，或在清理时又写日志，日志本身分不出来，请按 `at` 核对源码。
- 每个包和用例都要有开始和终态，用例的输出须落在两者之间，包结束后不再接受它的事件。每个事件的动作、必需字段和类型都按 `go test -json`、`go build -json` 核对，`Elapsed` 可以不写，写了须是 JSON 数字、非负且不超出 float64；`artifacts` 须有非空的 `Path`，只看有没有，不读取也不回显；`output` 的 `OutputType` 可以不写或为空，写了须是 `frame`、`error`、`error-continue`；不合法的只计数，不采信也不回显，整份日志算证据不足；换 Go 版本后出现新动作也会这样。基准测试在日志里没有终态，所以不支持带 `-bench` 的日志。整包从日志里消失时，`summarize` 看不出来，见下文第 7 条。
- 有 `.git` 时，Git 命令报错就拒绝运行。
- `summary.json` 含提交、编译与运行的内存峰值、耗时、各组及合计虚拟秒数、种子、倍率、跳过原因和日志摘要。
- 自测只编译临时小模块，不编译游戏，也不碰共享锁。

## 执行器接入

1. 只接受上表线名和完整 SHA，不接受命令、路径或环境变量。
2. 先取得项目共享测试锁，持有到本程序退出。`--slots-held` 填实际持有的槽数，同时运行的线数不会超过它。本程序不取锁，也证明不了锁。
3. 初次接入用 1。拿到 `build_peak_mib` 和各线 `peak_mib` 后，再决定能否持 2 至 3 个槽并行。
4. 执行时限须大于所选线的 `minutes`（见 `simlines.py list`）加编译时间。要中途停止，须连同测试进程一起结束（它在自己的进程组里），确认退出后再放锁；本程序被强行结束时来不及写摘要。
5. 隔离副本没有 `.git` 时，回执写 `sha_verified: false`，由执行器自己证明提交。
6. 把 `summary.json` 交回请求方，原始日志留在执行端。跳过原因是用例写的原文，可能含路径，交回前由执行端另做脱敏。`full` 模式也可把 `go test -json` 日志交给 `summarize`，补上跳过名单。
7. 使用 `summarize` 前，执行器自己核对任务终态、原日志摘要（对照回执的 `log_sha256`）和包数（`packages`）。

中断回放 `server/tools/replay` 要独占全部槽，不在这里，也不与这些线并行。
