# AI 玩法开发

本分支起点为上游 v0.2.3（`b28455e`），包含本地已有的出生宠物修改。开发服使用独立存档。

## 启动开发服

完整检出 `ai-game` 后，准备 Go 1.27.1 和 Node.js 22.13+，在仓库根目录执行 `bash run-ai-dev.sh`。脚本会构建客户端与服务端，浏览器打开 `http://127.0.0.1:8801/` 即可试玩。

同级的 `original/saserver-v0.2.3-linux-amd64` 存在时，脚本优先使用其中的网页和资源。也可以用 `STONEAGE_RELEASE_DIR` 指向完整的 v0.2.3 发布目录，或设置为 `.` 使用当前检出。只启动已编译的开发服时使用 `bash run-ai-dev.sh --no-build`。开发服的配置和存档位于 `.local/`。

### 核验原版功能发布候选

在 `server/` 下用候选二进制的同一份源码和构建标签运行全量测试，并将 `go test -json -count=1` 的输出交给 `go run ./tools/gmsvcheck`。测试时将 `STONEAGE_TEST_DATA` 指向候选实际使用的游戏数据。核验会报告缺失、跳过或失败的必测用例。用 `go run ./tools/gmsvcheck -pattern` 可生成定向复验的 `-run` 参数。

### 在出生村试玩巡路试行

选择萨姆吉尔出生。在村长家的出生点旁，点击「巡路员阿砾」，接下「巡路试行」领一件耐久力回复药。可以接受原生战斗挑战、支付 10 石币，或从「用物品换通行」里选择交一件耐久力回复药或气力回复药。两种药都能从萨姆吉尔药剂师处买到，先前领到的旧补给也仍可交付。在登记后召唤陪玩，队长也可以带自己的 AI 队友一起挑战。

配置模型后，同一菜单有「自由交谈」。试着输入「我能用耐久力回复药换通行吗？」。NPC 如果提出可行的交易，服务端会弹出准确的确认项。结算成功会到达村里，并在角色存档中记录通行资格。此后无需再次支付。开发脚本默认启用该委托，使用 `STONEAGE_AI_TRAIL=0` 可关闭。

## AI 玩家与陪玩

开发启动脚本默认启用 AI 玩家。也可用 `STONEAGE_AI_PLAYERS=0` 关闭。角色会在真人附近的可走格出现，有稳定的角色 ID、名称、定位、等级、装备和宠物。它们会走动并参与原有野外遇敌，战斗进度随角色档案写入该开发服的 SQLite。

自主冒险者路过普通商店时，会用自己的石币按标价买下买得起、符合装备条件且能提高攻击力的武器，当场换上并把旧武器留在背包里。装备和余额保存在冒险者档案里。

冒险者也会把野战掉落以及背包里用不上的普通道具卖给愿意收购的店铺。收入按店铺的原有收购价计算，身上的装备和可用于战斗的回复道具会留着。

医护冒险者恢复独立行动后，如果用完了战斗中能补耐久的药，经过有货的药店时会按标价补一件。补给从自己的余额支付。

- `/companion` 从当前可用角色里匹配等级相近的队友。如果队伍缺回复道具，等级接近的候选里会优先选带药的。需要在可组队地图上，并且你是队长或独行。
- 独行时，面向相邻的空闲模拟玩家，点原生「组队」按钮即可邀请眼前这位冒险者，你会成为队长。
- `/companion dismiss` 在没有战斗或交易时解散陪玩。陪玩跟随队伍移动，战斗中会为自己和出战宠物选择动作。
- `/tell 石芽·AI 你的宠物是什么？` 可以询问附近模拟玩家的身份或宠物。使用你当前看到的名字。
- 面向一格之外、空闲且未组队的 AI 玩家，按 `Ctrl+T` 打开原生交易窗口。放入想卖的普通道具，AI 会按物品原价的三分之一报价（最低 1 石币）。如果 AI 有道具可出售，它会在聊天栏报出品名和价格，按该价格放入石币即可看到它把道具放到窗口。每次选择买或卖，锁定后再确定。AI 的钱和道具来自自己的档案，交易成功后双方一起存档。
- 靠近自己召来的陪玩时，队长可输入 `/companion trade` 打开同一个原生交易窗口。交易期间移除陪玩会取消交易。

接通模型后，自主冒险者会根据地图、体力和附近遇敌区，在探路、练级和休整之间选择。训练目标使用服务端地图与碰撞规则寻找可到达的遇敌格。目标随角色档案保存，后台每个角色最多每 90 秒发起一次计划。

默认战术下，陪玩会用随身道具照顾耐久最低且不足一半的队员，药品按原战斗规则消耗。启用模型后，队长可以用密语下达战术，例如「集火我打的目标」「这几回合先防御」或「有回复药就帮我补血」。集火跟随队长在当前回合实际选中的敌人，指定补血时只照顾队长。其他玩家可以交谈，但不能修改这支队伍的战术。

模型未配置或尚未给出目标时，自主冒险者也会找附近可步行到达的练级区，由原版遇敌规则决定是否开战。移动、战斗和交易可以用规则驱动。模拟玩家交易普通道具。

## 真人和居民怎么用脚本

### 真人操作

进游戏后点游戏画面右上角的「辅助」，在右侧「脚本」通过「选择现成脚本」打开任务目录。目录按任务分类，并根据角色当前地图、任务旗标、队伍状态和背包判断是否能启动。找不到想跑的项目时，勾选「也显示当前不可运行的脚本」查看缺什么。选中后可展开「查看完整任务流程」。

启动时核对窗口列出的羽毛、机票、材料、宠物或石币上限。任务中途需要重新授权交通道具时，点「继续」确认本次使用。取消保持道具未授权，已经手动到达下一段时仍可按实际进度继续。停止后重新选择同一脚本，服务端会从角色当前的原生任务阶段判断下一步。

| 想做的事 | 目录任务 ID |
| --- | --- |
| 渔村传送练级 1–140 | `fishing-training-140` |
| 成人礼／五兄弟之谜 | `quest:adult-rite`／`quest:five-brothers` |
| 四大精灵洞窟连做 | `quest:elemental-caves` |
| 精灵王人物转生 | `native-character-rebirth` |
| 英雄岛连做 · 四圣石与金虎 | `quest:hero-island-campaign` |
| 捕捉 Lv.1 斑尼迪克 | `capture:812` |

「常用」可切换自动战斗或快速战斗，开关减少野怪、野外自动恢复和普通野怪自动逃跑。原地等怪使用所在地图的原生遇敌区，主动等怪时恢复正常遇敌判定。需要设置出招、回复来源和阈值时，从侧栏或系统菜单打开「辅助设置」。水灵滋润仍按原生要求在战斗中使用。

### 居民调用

居民的服务端决策在 [`chooseResidentIntent`](server/internal/world/ai_resident_intent.go) 根据地图、任务阶段、战力与物品选择当前可执行的行动。[原生任务阶段](server/internal/activities/flows.json) 和 [脚本执行器](server/internal/world/ai_resident_script.go) 负责移动、NPC 交互、战斗和交付。野外遇敌、回复和赶路逃跑也由服务端按现有规则执行。真人的目录 ID 属于已登录角色的控制入口，居民在世界循环内启动规则允许的脚本或子步骤。

居民实走过的路线和原生任务进展由[路线学习](server/internal/world/assist_learning.go)及[任务流程学习](server/internal/world/assist_learned_workflow.go)记录。完成一个可验证的原生任务步骤后，居民会保存已完成的步骤和已验证的入口，重启后继续积累。同一个任务可记录多个入口。完整行程通过验证后，真人可在「居民任务」里选择，居民也可复用其中已验证的路段。

规则处理常规步骤。出现卡点时，[居民脱困](server/internal/world/ai_resident_stall.go)先尝试当前任务中符合原生条件的已验证步骤。无可用步骤且配置了模型时，模型可从本次允许的候选中给出建议。服务端重新核对原生条件后，才会执行模型选中的任务步骤。

### 协议调试

角色进入地图后，通过现有游戏 WebSocket 发 `AssistCatalogReq` 获取当前目录，再向选中的 ID 发 `AssistTaskControl`。例如角色满足成人礼条件时可发送这条消息。

```json
{"t":"AssistTaskControl","action":"start","id":"quest:adult-rite"}
```

用 `pause`、`resume`、`stop` 控制任务，读取 `AssistTaskStatus` 的状态和原因。等待交通道具的暂停会附 `ticket`。只有用户确认后才在 `resume` 附 `confirmTicket: true`。其他开支确认以目录和[协议定义](proto/messages.json)为准。

这里记录的是 `ai-game` 分支的功能。实服版本见 [发布与验收记录](https://github.com/adwasd-dvd/stoneage-web/issues/124)。

## 自由对话入口

在宿主机的普通终端进入 `development/`，使用已编译的开发服执行以下命令。缺少二进制时省略 `--no-build`，并使用 Go 1.27.1。

```bash
bash run-ai-dev.sh --no-build --ai-login
bash run-ai-dev.sh --no-build --ai-models
export STONEAGE_AI_MODEL=从上面选择的模型ID
bash run-ai-dev.sh --no-build --ai-probe
bash run-ai-dev.sh --no-build
```

第一条会打印 OpenAI 授权链接。用同一台电脑的浏览器打开并确认权限，再查看终端结果。服务端用官方授权端点交换凭证，核对回调状态、签名、客户端、身份和订阅权限。Linux 默认把凭证保存在 `~/.config/stoneage-ai/chatgpt-session.json`，权限为 `0600`。访问令牌临近过期时自动刷新。授权或刷新失败后可重新运行登录命令。可在 ChatGPT 的设置中断开此应用并查看用量。 [授权流程](https://developers.openai.com/siwc/token-sharing-open-source/sign-in) · [续期](https://developers.openai.com/siwc/token-sharing-open-source/profiles-and-sessions)

`--ai-models` 按账号的模型目录列出可选模型 ID。`--ai-probe` 会区分订阅不可用、达到用量限制和模型不受支持。刷新凭证确认失效时，请重新执行 `--ai-login`，它会沿用原注册。临时服务故障会保留现有授权。 [模型目录](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference) · [错误处理](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery)

如果 Mini PC 没有桌面浏览器，从你正在用的电脑开一个 SSH 会话，同时转发授权回调和游戏端口。将下面的主机名换成 Mini PC 可用的 SSH 地址。

```bash
ssh -o ExitOnForwardFailure=yes \
  -L 127.0.0.1:14550:127.0.0.1:14550 \
  -L 127.0.0.1:8801:127.0.0.1:8801 happy@minipc-n5105-12g
```

在这条 SSH 会话的 Mini PC 终端进入 `development/`，运行 `STONEAGE_AI_CALLBACK_PORT=14550 bash run-ai-dev.sh --no-build --ai-login`。在发起 SSH 的电脑上打开终端输出的授权链接。保持 SSH 连接，授权后继续在 Mini PC 终端选择模型并启动开发服。浏览器用 `http://127.0.0.1:8801/` 进游戏。回调的两端都监听 `127.0.0.1`，授权凭证保存在 Mini PC。 [OpenAI 回调规范](https://developers.openai.com/siwc/token-sharing-open-source/sign-in)

开发版默认关闭模型。配置模型后，服务只允许监听本机回环地址，供服主自用测试。进入游戏并站在配置的角色两格之内，点击 NPC 选择「自由交谈」即可在原生窗口输入，「原有选项」进入 NPC 原来的交互。聊天栏也接受 `/npc` 打开菜单，或用 `/npc 你想说的话` 直接发送。

提交原生对话输入后，等待窗口会显示 NPC 正在考虑。按「取消」或 Esc 可以结束这次请求，迟到的回复不会再弹出或进入对话记忆。

只配置模型和令牌时，服务端加载[内置角色档案](server/cmd/saserver/ai_profiles.json)。除了四个出生村的向导和萨姆吉尔武器店店员，琉璃洞窟故事里的拉鲁、伊布、大地守护兽、女神蒂亚特和大地的主人也能自由交谈。各自只给自己经手的线索。项链补发、日记交接、过关和最终交付走原有选项。

NPC 也能看到提问时的游戏时段、玩家等级、队伍人数和出战宠物是否已设置。守卫能根据原生关卡规则说明此刻能否挑战，以及从哪里触发挑战。

每条线路分别在 SQLite 按玩家角色与 NPC 档案 ID 保存最近四轮对话，重新登录后可衔接话题。同名 NPC 各有独立记录。任务阶段或道具条件发生变化后，不再适用的受限提示及相关聊天不会随新请求发送。任务进度、报价与支付以服务端结算为准。

批购和免战交易确认后，成交记录会与支付、背包或任务进度一起存档。即使早先的聊天已经滚出记忆窗口，原来的 NPC 也能回顾玩家最近三笔成交。角色总共保留最近 24 笔，线路和 NPC 各自隔离。未确认、取消或失败的报价不会进入成交记忆。

自由交谈提出的报价取消、过期或未能结算时，按结果窗口的「确定」可直接继续商量。从巡路固定菜单选择的报价则返回巡路菜单。

| 环境变量 | 内容 |
| --- | --- |
| `STONEAGE_AI_MODEL` | owner 的订阅授权可用的 Responses API 模型 |
| `STONEAGE_AI_SESSION_FILE` | 可选。本机 OAuth 会话文件的绝对路径，用于分开不同的注册 |
| `STONEAGE_AI_TOKEN_FILE` | 兼容手动提供的短期访问令牌文件。此模式由使用者自行续期 |
| `STONEAGE_AI_PROFILES_FILE` | 可选 JSON 角色档案列表，用于替换内置档案 |

每份自定义档案可指定 `id`、`floor`、`name`、原始出生中心坐标 `at`、`role`、`facts`、按任务阶段筛选的 `lore` 和 `offers`。一条线索可用 `requiresItems` 指定道具栏里必须都有的物品，或用 `missingItems` 指定必须都没有的物品。同一地图有重名 NPC 时需要指定 `at`。服务端启动时检查角色绑定和能力类型。原来的单 NPC 环境变量仍可用，将 `STONEAGE_AI_NPC_NAME`、`STONEAGE_AI_NPC_FLOOR`、`STONEAGE_AI_FACTS_FILE` 一起传入，另可指定 `STONEAGE_AI_OFFERS_FILE`。

凭证由服主对这个应用单独授权，存放在 Git 仓库之外。开发服使用流式 Responses 请求，运行 `--ai-probe` 可以独立确认模型和凭证是否可用。

### 切换模型与对比

先按上述步骤跑通 ChatGPT，留下一份结果，再切换 Claude 和本机模型。同一个开发服使用相同的角色档案、记忆与游戏规则。

| `STONEAGE_AI_PROVIDER` | 设置 |
| --- | --- |
| `chatgpt`（默认） | `STONEAGE_AI_MODEL` 加已授权的本机会话 |
| `claude` | `STONEAGE_AI_MODEL` 加 `ANTHROPIC_API_KEY`，调用 Claude Messages API |
| `local` | `STONEAGE_AI_MODEL` 设成本机模型名称。可用 `STONEAGE_AI_LOCAL_URL` 指定 OpenAI 兼容服务的回环地址，默认 `http://127.0.0.1:11434/v1` |
| `off` | 关闭模型调用，保留规则驱动的 AI 玩家 |

在选定后端与模型的终端分别运行 `bash run-ai-dev.sh --no-build --ai-probe` 和 `bash run-ai-dev.sh --no-build --ai-eval`。对比命令向每个后端发送相同的八个场景，涵盖批购、守卫通行、陪玩集火与补血、拒绝非队长的指令，以及模拟玩家练级和休整。陪玩和模拟玩家的场景使用与游戏相同的提示。每个场景最多等待 30 秒，输出 JSON Lines，包含是否符合场景约束、耗时和模型回复。评估用固定输入，不读取或写入游戏存档。 [Claude Messages API](https://platform.claude.com/docs/en/api/messages/create) · [Ollama 兼容接口](https://docs.ollama.com/api/openai-compatibility)

### 报价规则

普通道具店可配置 `{"bulk":{"minimum":3,"maxDiscount":15}}`。例子允许至少买三件，最多便宜 15%。模型从店铺真实货单中提出品项和数量。服务器按单价取整计算总价，并在玩家确认时检查存款、背包空位和等级。声望商品与特殊商店继续使用原有选项。

守门 NPC 可配置 `{"pass":{"gold":80,"itemId":123,"itemCount":2,"event":42,"to":[1000,10,20]}}`，其中编号、事件和坐标仅为格式示例，部署时需选择这名 NPC 对应的实际值。`gold` 和 `itemId`/`itemCount` 是两种可单独启用的付款方式。对话提出其中一种后，原生窗口明确写出代价。服务器要求角色正在进行指定事件、通过守卫原条件、独行，且目的地可走。确认后扣款或收道具，完成配置的事件步骤并放行。报价 45 秒过期，同一确认序号只结算一次。

同一个守卫可以用 `items` 配置多个物品方案，例如 `"items":[{"itemId":123,"count":2},{"itemId":456,"count":1}]`。每笔交易只收玩家选定的那一种，数量由配置决定。单物品的 `itemId`/`itemCount` 写法仍可用。守卫可配置最多八种物品，报价后如果条件或所选物品的数量要求变了，玩家要确认新报价。

## 任务背景资料

| 来源 | 用途 |
| --- | --- |
| [99ds 攻略](https://www.99ds.com/guide) | 按任务和 NPC 查条件、物品、地点。坐标标注为该站服务器的资料，使用前对照本地地图与服务端数据。 |
| [粉丝家园任务库](https://shiqijiayuan.com/tasks/) | 确定任务属于哪个版本，查前置和奖励的线索。索引仍标注待核验，适合用来找交叉来源。 |
| [石器俱乐部任务攻略](https://www.shiqi.club/renwu) | 核对版本脉络、区域剧情与不同运营版本的差异。原型以 v0.2.3 采用的 8.0 背景为基线。 |

资料用于核对世界背景和理解任务结构。给 NPC 的本地资料由作者整理成短事实，注明适用版本、角色知情范围和提示时机。玩法条件以本地服务端数据为准。早期实例可围绕村庄分工、洞窟补给、通行凭证和宠物照料设计。新增关口事件采用原创角色、台词和情节。NPC 的私有知识与当前玩家任务进度由服务端选择，网页资料不直接当成提示指令。

琉璃洞窟档案参考了 [99ds 的四洞窟索引](https://99ds.com/guide)、[粉丝资料库的版本归类](https://data.shiqi.club/tasks/version/1-82/index.html) 和 [石器俱乐部的洞窟路线](https://www.shiqi.club/renwu/page/lldk.html)，再用本地 NPC 参数和 `TestJarugaRuri39` 核对关口与事件顺序。站点坐标和推荐等级不进入 NPC 台词。
