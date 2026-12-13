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
