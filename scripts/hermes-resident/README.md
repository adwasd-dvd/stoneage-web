# 隔离居民生涯实验（#2670）

本目录只用于合成世界。正式服务器没有启用入口。运行时只能选一种控制方式。

- `native` 使用当前整合线的居民决策，不接外部模型。
- `hermes` 独占一位居民的高层决策。每个游戏小时交给 Hermes 一次观察窗口。它可以在窗口内多次调用游戏工具。剩余时间保持当前活动，失败时也不调用原生规划器兜底。
- 不启动 Rakazo 或 Hindsight。技能、反省、记忆由 Hermes 提供。每三小时和末回合执行内置复盘。下一窗口清掉对话，保留技能和记忆。技能写入和检索均可能失败，文件存在只证明写入。

游戏工具执行现有 STW、分段练级、就医、普通加点、战骑资格检查、本地脚本、采猎、市场售货、返村及断点恢复。游戏仍负责所有资格、收费、战斗和执行状态。部分工具内部使用游戏原有选择逻辑，例如本地任务推荐。停止仅针对本人的练级辅助。状态仅涵盖当前合成居民。未提供任意命令、通用文件操作、宿主机工具或直接写物品接口。

## 运行条件

在共享队列内执行，编译使用共享 Go 缓存和 `-p 1`。核查两端可用空间。需要已有游戏测试数据，含 `STONEAGE_TEST_DATA`、`STONEAGE_FISHING_AREA_TEST_DATA` 与 `STONEAGE_SCRIPT_TEST_DATA`。控制端使用受信的 Hermes Agent 0.23.0 源码及配套 Python 环境。建议使用隔离账号，先备好依赖。工具白名单不能替代进程隔离。不要载入真人的配置或技能。

从仓库根目录编译。以下变量分别指向私有临时目录、Hermes 源码目录和其 Python 解释器，路径使用绝对路径。二进制分开编译时，世界端只需要 world；控制端保留 provider、游戏已有的 Luna 授权和 Hermes。远端可用受信的本地可执行包装程序代替 world，透传标准输入输出、游戏种子和控制方式，进入隔离队列运行同一测试。不要转发会话。

```sh
umask 077
(cd server && go test -tags resident_replay -p 1 -c -o "$WORK/world" ./internal/world)
(cd server && go test -tags resident_replay -p 1 -c -o "$WORK/provider" ./cmd/saserver)
python3 -B scripts/hermes-resident/replay.py native --world "$WORK/world" --hours 12
python3 -B scripts/hermes-resident/replay.py hermes --world "$WORK/world" --hours 12 \
  --provider "$WORK/provider" --python "$HERMES_PYTHON" --hermes "$HERMES_ROOT" \
  --home "$WORK/cold"
```

Hermes 模式实际消耗 Luna 用量。只在控制机回环地址临时监听，随机凭据随进程结束失效。每轮最多 180 次请求，每请求最多 400000 字节。这是请求限制，不能保证总 token 用量。不要用服务端启动命令运行测试。对照组不需要模型或 Python 第三方依赖。

再次运行使用另一个全新目录，例如 `--home "$WORK/next" --learned "$WORK/cold/profile"`。只从本人可信的合成档复制技能和记忆 Markdown。新角色从同一初始条件开始，不继承角色等级和物品。这测试跨局复用，不代表游戏内投胎已通过。默认种子 42 控制世界的主随机源，异步调度和模型输出仍可变化。

## 读数与撤回

- `HOUR` 输出小时、等级、现金、世界战斗序号、羽毛支出、战斗收入、事件缺口、独占控制执行次数。单角色、初始等级 6、现金 5000、经验 3 倍、战斗奖励设置 2。统一模拟时钟推进移动、战斗和脚本，模型调用消耗真实时间。
- `USAGE` 输出已完成请求的输入、输出、其中缓存输入、请求字节、耗时毫秒。缓存已包含在输入中。只统计收到用量的请求。`REVIEW` 到该小时结束为复盘。注意检查 `REJECT`、未完成的 `TRACE` 和等待填时。
- `PROFILE` 输出小时、记忆条目、偏好条目、技能文件数、记忆技能及日志等逻辑字节、Linux 进程峰值 RSS（KiB）和 CPU 秒。安装及依赖缓存另计。曲线受三小时重建会话影响。
- 只有 `SUCCESS` 且小时完整、无调用异常才适合统计完整结果。工具被调用不等于任务完成。分析技能是否有用应对比同版本多轮角色的升级、收入、卡住时长和调用成本。
- 结束时关闭输入，游戏使用内存数据库。保留脱敏汇总，按仓库约定处理临时档。下次使用 native 即为原生基线，无需修改存档、配置或重启服务。

`minutes` 在工具说明和校验中统一为整数 1–60。查询状态虽也传 1，却不消耗游戏时间。参数校验失败打印 `INVALID` 与字段名。模型提前结束时打印 `FILL` 与补足的时长，若已有任务仍会继续。原生组没有外部决策窗口，整小时均通过 `FILL` 推进。不要将这些时间算作模型主动等待。可以从本目录执行 `python3 -B -m unittest -v test_game_tool`，无需模型。
