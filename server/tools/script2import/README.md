# 两套社区脚本库的校验与执行覆盖

基线为 `87fe182fd`。源文件、逐条校验表和生成的全量本地库留在本地。下表以源脚本为分母，重复文件包含在分母中。真人和居民列使用原生程序 ID，别名和片段不增加分子。

| 来源 | 源脚本 | 基线原生主程序 | 真人面板注册 | 居民静态试跑候选 | 两端注册且为试跑候选 | 本批新增双端完成证据 |
|---|---:|---:|---:|---:|---:|---:|
| ASSA | 415 | 328（79.0%） | 11（2.7%） | 59（14.2%） | 11（2.7%） | 1（0.24%） |
| 脚本2 | 1159 | 30（2.6%） | 25（2.2%） | 30（2.6%） | 25（2.2%） | 1（0.09%） |

脚本2 基线还有 15 个片段，10 个注册到真人面板，15 个由居民解释器登记。本批两个程序均可从真人面板启动，也可显式分派给居民。合成库有 359 个主程序和 15 个片段，保留旧库 ID 和别名。居民自动候选数据只反映入口索引及指令资格。自动挑选交通程序还要满足居民的当前目标、地图和成本条件。本批验证使用显式分派。

## 全量静态复核

- ASSA 415 个正文来源。169 个语句已映射待路线实测，6 个绑定原生流程，143 个有待核对动作，11 个本服条件不适用，79 个待可读正文，7 个重复。静态映射和原生库登记均不代表已通过完整运行。
- 脚本2 1159 个正文来源。208 可用，282 可修，456 含未支持动作，199 校验不符，14 重复。1152 个干净 UTF-8，7 个含替换字符。静态路线比较发现 55 个与旧库可能重叠。
- 脚本2 共核对 497135 个坐标、4416 次切图、3152 次朝向对话。分别有 11687 个坐标问题、325 次切图问题、584 次 NPC 方位问题。对话框内容 5894 次，975 次未在本服 NPC 数据中匹配。
- 本批按两端执行证据复核。地城旅馆到地雷洞和渔村到鱼庄都从各自脚本入口出发、完成实际寻路和固定传送，分别到达地图 60049 的 (62,8) 和地图 2030 的 (59,44)。测试使用原版地图及 NPC 数据、新建角色和暂存数据库，关闭遇敌。历史居民试点结果不计作双端完成。
- 后续优先从 490 个可用或可修的脚本2 中选能验证到实际产物的补给、练级和抓宠流程。旧库先复核 169 个已映射程序的入口和原生动作。带 NPC 前置、战斗、队伍或客户端点击的程序需要对应夹具和分支验证。脚本2 的高频动作缺口包括听见、左按和使用道具，需逐类核对交互语义。转生需要具备真实前置进度的合成夹具。

## 重跑

先用本地 `docs/居民流程/build_catalog.py --output-dir <本地旧库报告目录>` 重新生成 ASSA 索引、转译盘点和原生库。以下命令从 `server` 目录运行，路径参数均指向本地文件。

```sh
go run ./tools/script2import \
  -src "$SCRIPT2_SOURCE" -data "$GAMEDATA" -fishing-data "$FISHING_DATA" \
  -old-index "$ASSA_REPORT/脚本索引.json" -old-routes "$ASSA_REPORT/旧路线线索.json" \
  -pilot tools/script2import/shared-routes.txt \
  -old-library "$ASSA_REPORT/原生脚本库.json" -old-pilot assa-9c276f024bf9 \
  -report "$SCRIPT2_REPORT" -library "$BATCH"

go run ./tools/script2import -assemble \
  -old-library "$ASSA_REPORT/原生脚本库.json" \
  -existing-pilot internal/activities/imports/script2-pilot.json \
  -batch "$BATCH" -library "$COMBINED_LIBRARY"
```

合成文件经 `activities.LoadScripts` 校验，可供已有的 `STONEAGE_AI_NATIVE_RESIDENT_SCRIPTS` 入口加载。用 `STONEAGE_ASSA_TEST_LIBRARY` 指向生成的旧库，`STONEAGE_TEST_DATA` 指向原版数据，再运行 `go test ./internal/world -run 'TestSharedImportRoutesComplete|TestImportedScriptEntryCoverage' -count=1 -v`。完整套件还使用 `STONEAGE_FISHING_AREA_TEST_DATA`。

## 批量检查脚本2（#761）

从 `server` 目录运行。输出目录应与线上库、原始脚本分开。每轮使用独立目录，便于比较相同 ID 的结果。

```sh
mkdir -p "$SCRIPT2_REPORT"
go run ./tools/script2import -all-candidates \
  -src "$SCRIPT2_SOURCE" -data "$GAMEDATA" -fishing-data "$FISHING_DATA" \
  -report "$SCRIPT2_REPORT" -library "$SCRIPT2_REPORT/batch.json"
```

`validation.csv` 保留所有源文件及校验细节。`batch.csv` 仅对 `ok` 和 `fixable` 逐个源 ID 记一行，不受试点配额或 `-pilot-max` 限制。片段不单独计数。`status` 是原始分类，`repairs` 是已执行的修正次数，`result` 有三种取值。

- `blocked` 表示试点入口检查未通过。`reason` 给出首个阻塞条件。换图原因不明、对话未验证、缺地图或入口、未处理的告警都阻止导出。暂停和购买仍需人工核对，具体行号见 `validation.csv` 的 `warnings` 列。
- `compile_error` 表示该程序或其片段未能单独转译并通过原生加载校验，其他程序继续检查。
- `native` 表示该程序及其片段可独立转译和加载。仅在整库再次通过 `activities.LoadScripts` 后替换目标库文件。命令失败时应保留之前的库，不能将其当作本轮产物。

批量模式只生成隔离验证输入，不自动注册或发布。按 ID 分别核验真人面板和居民执行情况。路线到站只能证明到达，抓宠、交付和练级等目标需要各自的结果证据。

### 在隔离世界按源 ID 验证

在完整检出目录的 server 下运行以下命令。使用全新输出路径，测试跳过、执行报错、数据缺行或 ID 重复时不可将本批判定为通过。

```sh
export STONEAGE_TEST_DATA="$GAMEDATA" STONEAGE_FISHING_AREA_TEST_DATA="$FISHING_DATA"
export STONEAGE_BATCH_LIBRARY="$SCRIPT2_REPORT/batch.json"
export STONEAGE_BATCH_RESULTS="$SCRIPT2_REPORT/results.jsonl"
go test ./internal/world -count=1 -run '^TestScriptBatch$' -timeout 25m &&
python3 tools/script2import/batch_report.py "$SCRIPT2_REPORT/batch.csv" \
  "$STONEAGE_BATCH_RESULTS" "$SCRIPT2_REPORT/routes.csv"
```

每个主程序使用独立 SQLite 世界，实际加载候选库。合成角色等级 30，空包、无随机遇敌，从入口或两格内可走位置出发。按面板控制消息和居民显式分派分别执行。模拟时钟每轮各推进 500 和 200 毫秒，补移动令牌，最多 4000 轮。居民最多允许 3 次原步恢复。自动试跑资格独立核对，未验证居民自主选择。双方均结束、到达相同编译终点且起终点不同、石币与物品数量无净变化才计双端到站。任务、抓宠、练级与材料产出需另外验收。逐条结果只在本地使用。

额外设置 `STONEAGE_BATCH_QUALIFIED=1` 可用另一批合成角色预置各自契约列出的最低等级及任务完成标记，复测通关条件。此模式只用于定位前置缺口，结果文件必须独立，不合并计入普通角色直接可用数。

## 北岛找里奥系列（#1204）

在 server 目录用 Python 3 运行以下命令。请沿用上文的游戏数据环境变量，各路径均用绝对路径。输入依次为达那素材候选库、原批量翻译库和脚本2根目录。输出路径必须尚不存在。

```sh
python3 tools/script2import/leo_routes.py "$DANA_LIBRARY" "$SCRIPT2_REPORT/batch.json" "$SCRIPT2_ROOT" "$LEO_LIBRARY"
```

生成器核对两个输入库的内容摘要、两份修复源文件的内容摘要和原目录 17 个相对路径的 ID。保留原库全部条目，补 11 条已翻译路线与 2 条修复路线。不会激活候选库。

- 第 2、7、9 站可分别从霍村或萨村出发。萨村路线保留打过守关 NPC 后继续的提示。第 9 站霍村路线将同一原始行中的地图和坐标分开执行。
- 第 5、6 站共用一条脚本。角色在地图 100 的（657,629）停下找里奥，玩家决定是否继续。原终点（661,603）不可走，相邻的（661,602）也无法从第 5 站走到，改在可达的（658,601）停下，请在附近寻找。居民遇到人工暂停时需要另行处理。
- 以下命令只检查这 17 个入口。请逐条检查结果文件中的实际终点和暂停点。到站只说明带路完成。脚本不自动交换，也不保证里奥当时在场。

```sh
export STONEAGE_BATCH_LIBRARY="$LEO_LIBRARY"
export STONEAGE_BATCH_RESULTS="$SCRIPT2_REPORT/leo-results.jsonl"
ids=$(python3 - "$LEO_LIBRARY" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as f:
    rows = json.load(f)["programs"]
ids = [p["id"] for p in rows if p.get("folder") == "尼斯大陆任务 › 北岛任务 › 找里奥系列"]
if len(set(ids)) != 17:
    sys.exit("找里奥目录与预期不符")
print("|".join(ids))
PY
) && go test ./internal/world -count=1 -run "^TestScriptBatch$/^($ids)$" -timeout 10m
```

结果文件须为新路径，且包含 17 条不同 ID。手动暂停处需要另验继续，测试进程通过本身不代表到站。

## 海底关卡跨村交通（#1210）

在 server 目录从北岛找里奥候选库继续合并，输出到新路径。生成命令仅写本地文件。保留原任务文件和原生收费门的独立入口。

```sh
python3 tools/script2import/sea_routes.py "$LEO_LIBRARY" "$SCRIPT2_REPORT/batch.json" "$SEA_LIBRARY"
STONEAGE_CROSSING_LIBRARY="$SEA_LIBRARY" go test ./internal/world -count=2 -v -run '^Test(VillageCrossings|SeaPass)'
```

核对每条路线的真人、居民、付费前断点和付费后断点四项结果。九条路线连接奇努伊、塔姆塔姆、福村和霍特尔。真人出发前确认 300 石币，单人到达海底关卡时才支付。居民需在预留补给后仍有足够石币，同一收费门沿用原有冷却。出关后从实际落点步行到目的村。源脚本的鼠标点击不作为支付授权。候选库中用暂停标记关卡，只有服务端核对过的具体版本才可转成收费步骤。

## 导入脚本暂停点盘点（#2540）

只读分析导入库，按每个程序内的 `flow.pause` 计数。同一程序多处暂停分别判断。子程序单独计数，循环和多次调用不重复计数。结果描述脚本可能走到的步骤，未测量实际到达次数。

在 server 目录运行。三个输入分别为合并库、STW 原目录和 ASSA 原目录。脚本只输出汇总。可追加 `--csv 新文件路径` 在本地保留程序 ID、从零开始的 PC、原行号、依据和建议。明细留在仓库外。单元测试使用合成数据。

```sh
python3 -B tools/script2import/pause_catalog.py "$SCRIPT_LIBRARY" "$STW_ROOT" "$ASSA_ROOT"
python3 -B -m unittest discover -s tools/script2import -p test_pause_catalog.py
```

本次库共 998 个程序。114 个含暂停，合计 200 处，涉及 19 种用途。99 个程序只有一处暂停，15 个有多处，其中 11 个需要不同处理。

| 暂停用途 | STW | ASSA |
| --- | ---: | ---: |
| 守桥装备分支 | 34 | 0 |
| 海底收费门 | 9 | 0 |
| 搜索目标 | 42 | 4 |
| 其他挑战 | 13 | 11 |
| 战后领取 | 0 | 3 |
| 对话交付 | 7 | 16 |
| 任务前置 | 1 | 2 |
| 练级 | 9 | 0 |
| 路线选择 | 5 | 0 |
| 组队 | 1 | 3 |
| 设置 | 1 | 2 |
| 捕捉准备 | 0 | 11 |
| 物品准备 | 0 | 7 |
| 宠物准备 | 0 | 7 |
| 装备准备 | 0 | 4 |
| 资金 | 0 | 1 |
| 起点 | 0 | 3 |
| 人工选择 | 0 | 2 |
| 失败恢复 | 0 | 2 |
| 暂停点合计 | 122 | 78 |
| 含暂停的程序 | 69 | 45 |

- 守桥分类核对装备条件、同名标签、前后路点及地图，按 `script_bridge.go` 和 `TestScriptBridgeLibraryBranches` 处理重复路点。地图 100 有 15 处，地图 200 有 19 处。真人倒计时应限于已接入且本次条件满足的挑战。其余挑战仍需确认对象和放行条件。
- 收费门由导入器生成，原行指向关卡操作。预算和付费仍走 `assist_village_crossing.go` 的版本与位置检查。暂停分类没有支付权限。
- 其余 157 处仅识别意图。ASSA 的 78 处暂停均不带参数，部分提示在导入后变成空步骤。通过路径摘要和原行号回查提示、前后指令，保留失败出口和选择。STW 两处无参暂停从相邻等级提示恢复语义。对话、领奖、搜索和升级须分别核实结果。
- 统计包含库中已标不可用的 3 个 ASSA 程序，共 6 处。工具不改编译、运行策略或可用状态。库文件及涉及的原文件版本已固定，摘要不符时停止。更新版本时先重新核对规则和逐行明细，再更新摘要。原文件摘要按库内含暂停程序的顺序，依次累加程序 ID 的 UTF-8 字节和完整原文件 SHA-256 的二进制值，最后取 SHA-256。
