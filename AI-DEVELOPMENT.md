# AI 玩法开发

本分支起点为上游 v0.2.3（`b28455e`），包含本地已有的出生宠物修改。开发服使用独立存档。

## 启动开发服

完整检出 `ai-game` 后，准备 Go 1.27.1 和 Node.js 22.13+，在仓库根目录执行 `bash run-ai-dev.sh`。脚本会构建客户端与服务端，浏览器打开 `http://127.0.0.1:8801/` 即可试玩。

同级的 `original/saserver-v0.2.3-linux-amd64` 存在时，脚本优先使用其中的网页和资源。也可以用 `STONEAGE_RELEASE_DIR` 指向完整的 v0.2.3 发布目录，或设置为 `.` 使用当前检出。只启动已编译的开发服时使用 `bash run-ai-dev.sh --no-build`。开发服的配置和存档位于 `.local/`。

### 在出生村试玩巡路试行

选择萨姆吉尔出生。在村长家的出生点旁，点击「巡路员阿砾」，接下「巡路试行」领一件应急补给。可以接受原生战斗挑战，也可以付 10 石币或交回补给来免战。没有石币的新角色仍可以用补给通过。在登记后召唤陪玩，队长也可以带自己的 AI 队友一起挑战。

配置模型后，同一菜单有「自由交谈」。试着输入「我能用补给换通行吗？」。NPC 如果提出可行的交易，服务端会弹出准确的确认项。结算成功会到达村里，并在角色存档中记录通行资格。此后无需再次支付。开发脚本默认启用该委托，使用 `STONEAGE_AI_TRAIL=0` 可关闭。

## AI 玩家与陪玩

开发启动脚本默认启用 AI 玩家。也可用 `STONEAGE_AI_PLAYERS=0` 关闭。角色会在真人附近的可走格出现，有稳定的角色 ID、名称、定位、等级、装备和宠物。它们会走动并参与原有野外遇敌，战斗进度随角色档案写入该开发服的 SQLite。

自主冒险者路过普通商店时，会用自己的石币按标价买下买得起、符合装备条件且能提高攻击力的武器，当场换上并把旧武器留在背包里。装备和余额保存在冒险者档案里。

- `/companion` 从当前可用角色里匹配等级相近的队友。如果队伍缺回复道具，等级接近的候选里会优先选带药的。需要在可组队地图上，并且你是队长或独行。
- 独行时，面向相邻的空闲模拟玩家，点原生「组队」按钮即可邀请眼前这位冒险者，你会成为队长。
- `/companion dismiss` 在没有战斗或交易时解散陪玩。陪玩跟随队伍移动，战斗中会为自己和出战宠物选择动作。
- `/tell 石芽·AI 你的宠物是什么？` 可以询问附近模拟玩家的身份或宠物。使用你当前看到的名字。
- 面向一格之外、空闲且未组队的 AI 玩家，按 `Ctrl+T` 打开原生交易窗口。放入想卖的普通道具，AI 会按物品原价的三分之一报价（最低 1 石币）。如果 AI 有道具可出售，它会在聊天栏报出品名和价格，按该价格放入石币即可看到它把道具放到窗口。每次选择买或卖，锁定后再确定。AI 的钱和道具来自自己的档案，交易成功后双方一起存档。

接通模型后，自主冒险者会根据地图、体力和附近遇敌区，在探路、练级和休整之间选择。训练目标使用服务端地图与碰撞规则寻找可到达的遇敌格。目标随角色档案保存，后台每个角色最多每 90 秒发起一次计划。

默认战术下，陪玩会用随身道具照顾耐久最低且不足一半的队员，药品按原战斗规则消耗。启用模型后，队长可以用密语下达战术，例如「集火我打的目标」「这几回合先防御」或「有回复药就帮我补血」。集火跟随队长在当前回合实际选中的敌人，指定补血时只照顾队长。其他玩家可以交谈，但不能修改这支队伍的战术。

模型未配置、超时或忙时，默认行为仍可移动、战斗和交易。模拟玩家交易普通道具。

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

开发版默认关闭模型。配置模型后，服务只允许监听本机回环地址，供服主自用测试。进入游戏并站在配置的角色两格之内，点击 NPC 选择「自由交谈」即可在原生窗口输入，「原有选项」进入 NPC 原来的交互。聊天栏也接受 `/npc` 打开菜单，或用 `/npc 你想说的话` 直接发送。

只配置模型和令牌时，服务端加载[内置角色档案](server/cmd/saserver/ai_profiles.json)。四个出生村的村长家向导、萨姆吉尔武器店店员，以及琉璃洞窟十四楼的守护者可以自由交谈。店员可以谈批购。洞窟守护者会根据第 39 号事件是否进行或完成提供不同提示，该情节仍使用原有挑战规则。

每条线路分别在 SQLite 按玩家角色与 NPC 档案 ID 保存最近四轮对话，重新登录后可衔接话题。同名 NPC 各有独立记录。若服务端确认任务阶段已经变化，旧阶段的受限提示及相关聊天不会随新请求发送。任务进度、报价与支付以服务端结算为准。

批购和免战交易确认后，成交记录会与支付、背包或任务进度一起存档。即使早先的聊天已经滚出记忆窗口，原来的 NPC 也能回顾玩家最近三笔成交。角色总共保留最近 24 笔，线路和 NPC 各自隔离。未确认、取消或失败的报价不会进入成交记忆。

自由交谈提出的报价取消、过期或未能结算时，按结果窗口的「确定」可直接继续商量。从巡路固定菜单选择的报价则返回巡路菜单。

| 环境变量 | 内容 |
| --- | --- |
| `STONEAGE_AI_MODEL` | owner 的订阅授权可用的 Responses API 模型 |
| `STONEAGE_AI_SESSION_FILE` | 可选。本机 OAuth 会话文件的绝对路径，用于分开不同的注册 |
| `STONEAGE_AI_TOKEN_FILE` | 兼容手动提供的短期访问令牌文件。此模式由使用者自行续期 |
| `STONEAGE_AI_PROFILES_FILE` | 可选 JSON 角色档案列表，用于替换内置档案 |

每份自定义档案可指定 `id`、`floor`、`name`、原始出生中心坐标 `at`、`role`、`facts`、按任务阶段筛选的 `lore` 和 `offers`。同一地图有重名 NPC 时需要指定 `at`。服务端启动时检查角色绑定和能力类型。原来的单 NPC 环境变量仍可用，将 `STONEAGE_AI_NPC_NAME`、`STONEAGE_AI_NPC_FLOOR`、`STONEAGE_AI_FACTS_FILE` 一起传入，另可指定 `STONEAGE_AI_OFFERS_FILE`。

凭证由服主对这个应用单独授权，存放在 Git 仓库之外。开发服使用流式 Responses 请求，运行 `--ai-probe` 可以独立确认模型和凭证是否可用。

### 切换模型与对比

先按上述步骤跑通 ChatGPT，留下一份结果，再切换 Claude 和本机模型。同一个开发服使用相同的角色档案、记忆与游戏规则。

| `STONEAGE_AI_PROVIDER` | 设置 |
| --- | --- |
| `chatgpt`（默认） | `STONEAGE_AI_MODEL` 加已授权的本机会话 |
| `claude` | `STONEAGE_AI_MODEL` 加 `ANTHROPIC_API_KEY`，调用 Claude Messages API |
| `local` | `STONEAGE_AI_MODEL` 设成本机模型名称。可用 `STONEAGE_AI_LOCAL_URL` 指定 OpenAI 兼容服务的回环地址，默认 `http://127.0.0.1:11434/v1` |
| `off` | 关闭模型调用，保留规则驱动的 AI 玩家 |

在选定后端与模型的终端分别运行 `bash run-ai-dev.sh --no-build --ai-probe` 和 `bash run-ai-dev.sh --no-build --ai-eval`。对比命令会对每个后端发送相同的四个场景，输出 JSON Lines，包含动作是否符合约束、耗时和台词。评估用固定输入，不读取或写入游戏存档。 [Claude Messages API](https://platform.claude.com/docs/en/api/messages/create) · [Ollama 兼容接口](https://docs.ollama.com/api/openai-compatibility)

### 报价规则

普通道具店可配置 `{"bulk":{"minimum":3,"maxDiscount":15}}`。例子允许至少买三件，最多便宜 15%。模型从店铺真实货单中提出品项和数量。服务器按单价取整计算总价，并在玩家确认时检查存款、背包空位和等级。声望商品与特殊商店继续使用原有选项。

守门 NPC 可配置 `{"pass":{"gold":80,"itemId":123,"itemCount":2,"event":42,"to":[1000,10,20]}}`，其中编号、事件和坐标仅为格式示例，部署时需选择这名 NPC 对应的实际值。`gold` 和 `itemId`/`itemCount` 是两种可单独启用的付款方式。对话提出其中一种后，原生窗口明确写出代价。服务器要求角色正在进行指定事件、通过守卫原条件、独行，且目的地可走。确认后扣款或收道具，完成配置的事件步骤并放行。报价 45 秒过期，同一确认序号只结算一次。

## 任务背景资料

| 来源 | 用途 |
| --- | --- |
| [99ds 攻略](https://www.99ds.com/guide) | 按任务和 NPC 查条件、物品、地点。坐标标注为该站服务器的资料，使用前对照本地地图与服务端数据。 |
| [粉丝家园任务库](https://shiqijiayuan.com/tasks/) | 确定任务属于哪个版本，查前置和奖励的线索。索引仍标注待核验，适合用来找交叉来源。 |
| [石器俱乐部任务攻略](https://www.shiqi.club/renwu) | 核对版本脉络、区域剧情与不同运营版本的差异。原型以 v0.2.3 采用的 8.0 背景为基线。 |

资料用于核对世界背景和理解任务结构。给 NPC 的本地资料由作者整理成短事实，注明适用版本、角色知情范围和提示时机。玩法条件以本地服务端数据为准。早期实例可围绕村庄分工、洞窟补给、通行凭证和宠物照料设计。新增关口事件采用原创角色、台词和情节。NPC 的私有知识与当前玩家任务进度由服务端选择，网页资料不直接当成提示指令。

琉璃洞窟档案参考了 [99ds 的四洞窟索引](https://99ds.com/guide)、[粉丝资料库的版本归类](https://data.shiqi.club/tasks/version/1-82/index.html) 和 [石器俱乐部的洞窟路线](https://www.shiqi.club/renwu/page/lldk.html)，再用本地 NPC 参数和 `TestJarugaRuri39` 核对关口与事件顺序。站点坐标和推荐等级不进入 NPC 台词。
