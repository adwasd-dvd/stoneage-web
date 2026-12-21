# 石器时代 8.0 失落的世界 网页版

在浏览器里组队、抓宠、做任务。这个分支还加入了 **AI 居民**。他们有自己的角色、宠物和石币，会在村外遇敌、回村补给，也会把战斗进度存下来。基础行动由游戏规则驱动，无需接入模型。

[试玩 AI 居民](#快速开始) · [使用任务辅助](#任务辅助) · [查看截图](#截图) · [阅读手册](docs/手册.md) · [参与开发](#开发流程)

| 萨姆吉尔村 | 组队战斗 |
| --- | --- |
| ![萨姆吉尔村的地图、人物和任务栏](docs/screenshots/field-hud.jpg) | ![队伍与宠物参加回合制战斗](docs/screenshots/battle-party.jpg) |

## 快速开始

**想体验居民，请从本仓库的 `ai-game` 分支启动。** 上游 v0.2.3 发布包可单独体验基础游戏，不含本分支的 AI 功能。这里介绍本地开发版，线上功能以实际部署的版本为准。

1. 完整检出 `ai-game`，准备 Go 1.27.1 或以上版本和 Node.js 22.13 或以上版本。
2. 在仓库根目录用 Bash 运行 `bash run-ai-dev.sh`。首次启动会在 `.local/` 创建独立配置和存档。
3. 打开 [本地游戏](http://127.0.0.1:8801/)，注册账号、选线、创建角色。默认开启 AI 玩家，初始常驻冒险者数量为 8。

已有 v0.2.3 资源或想使用当前检出的客户端时，请看[资源选择与启动说明](AI-DEVELOPMENT.md#启动开发服)。想了解居民如何选任务，可读[居民调用](AI-DEVELOPMENT.md#居民调用)。

## 任务辅助

在支持辅助面板的客户端中，打开右上角的 **辅助 → 脚本 → 选择现成脚本**。可以搜名称、地图、道具或产物。选中任务后，先看执行范围和所需物品。

| 想做什么 | 启动前看什么 |
| --- | --- |
| 走到 NPC 身边 | 选「带路」时，到站后按提示自行交谈或挑战。 |
| 连做多段任务 | 核对当前阶段、队伍、背包和宠物空位，再确认羽毛、机票或石币的使用上限。 |
| 从中断处继续 | 先查任务进度和已有道具。重新选择同一脚本时，服务端会根据当前任务阶段判断下一步。 |

[真人操作与常用任务](AI-DEVELOPMENT.md#真人操作) · [脚本需要什么、消耗什么、得到什么](docs/脚本契约.md)

## 截图

<details>
<summary>展开查看登录、地图、战斗、捕宠、摆摊等游戏画面</summary>

| | |
|---|---|
| ![登录](docs/screenshots/login.jpg) 原版风格的登录画面 | ![萨姆吉尔](docs/screenshots/field-hud.jpg) 萨姆吉尔村：画面上方按钮、右上角楼层名与小地图、底部任务栏 |
| ![尼克斯](docs/screenshots/field-nyx.jpg) 尼克斯水城 | ![加鲁卡](docs/screenshots/field-bridge.jpg) 加鲁卡的木桥（贴地物件画在角色下面） |
| ![战斗](docs/screenshots/battle.jpg) 回合制战斗，敌人头上常显名字与等级 | ![攻击](docs/screenshots/battle-attack.jpg) 攻击演出：伤害数字、打中的星星 |
| ![捕捉](docs/screenshots/battle-capture.jpg) 捕捉宠物 | ![组队战斗](docs/screenshots/battle-party.jpg) 组队战斗 |
| ![宠物](docs/screenshots/pet-window.jpg) 宠物详细资料与扩展资料（含能不能骑） | ![任务](docs/screenshots/quest-window.jpg) 任务查询：可接任务与要找谁 |
| ![战斗设定](docs/screenshots/battle-settings.jpg) 战斗设定（智能战斗、自动遇敌、补血时机） | ![巴士](docs/screenshots/bus.jpg) 萨伊那斯的长毛象巴士站 |
| ![世界地图](docs/screenshots/world-map.jpg) 世界地图：看过的区域、去过的楼层、缩放与拖动 | ![聊天](docs/screenshots/chat.jpg) 头顶聊天气泡与聊天栏 |
| ![摆摊](docs/screenshots/vendor-sign.jpg) 摆摊：头上的招牌与地上的货摊 | ![看摊位](docs/screenshots/vendor-stall.jpg) 面向店家看清单、勾选购买 |

</details>

## 文档导航

| 文档 | 内容 |
|---|---|
| [docs/手册.md](docs/手册.md) | 架设、`config.yaml` 设定、玩法、GM 指令 |
| [AI-DEVELOPMENT.md](AI-DEVELOPMENT.md) | AI 开发服的启动、AI 玩家与陪玩、居民脚本、接入模型与自由交谈 |
| [ops/dashboard/README.md](ops/dashboard/README.md) | 研究看板的运行、数据访问与测试 |
| [AGENTS.md](AGENTS.md) | 开发与研究的协作规则（工单、分支、发布与重启、研究报告） |

<details>
<summary>其他启动方式与配置说明</summary>

### 方式一：直接用上游的发布包

上游 [Releases](https://github.com/OpenGameSys/stoneage-web/releases) 提供构建好的发布包（不含本仓库的 AI 功能）。下载两个文件：

| 文件 | 内容 |
|---|---|
| `saserver-<版本>-<平台>.zip` | 服务端（`windows-amd64` / `linux-amd64` / `darwin-arm64` 三选一）、客户端页面、原版数据 `gamedata/`、`config.yaml`、手册 |
| `assets-<版本>.zip` | 美术与音频（约 0.9 GB，三个平台共用） |

1. 解开平台包；
2. 把 `assets-<版本>.zip` 解到平台包里的 `assets/` 目录（解完 `assets/manifest.json` 要在这个位置）；
3. 启动服务端（没有命令行参数，设定都在 `config.yaml`）：

```bash
bin/saserver.exe
```

Linux / macOS 是 `bin/saserver`（第一次要 `chmod +x bin/saserver`；macOS 若提示无法验证开发者，`xattr -d com.apple.quarantine bin/saserver`）。

浏览器打开 `http://127.0.0.1:8800/`，在登录页点"注册新账号"，选线路、建角色就能进游戏。

### 方式二：从源码构建

需要 [Go 1.27.1+](https://go.dev/dl/)（服务端，版本见 `server/go.mod`）和 [Node.js 22.13+](https://nodejs.org/)（客户端，只用来去掉 TypeScript 类型，不需要 `npm install`）。
`assets/` 与 `gamedata/` 都在仓库里，clone 下来就齐了（约 1 GB）。

```bash
cd server && go build -o ../bin/saserver ./cmd/saserver   # Windows 输出成 ../bin/saserver.exe
cd .. && node client/build.mjs                            # 构建客户端到 client/dist/
bin/saserver                                              # 设定在 config.yaml
```

然后同样打开 `http://127.0.0.1:8800/`。在 `server` 目录运行 `go vet -p 1 ./... && go test -p 1 ./...` 可用仓库数据验证服务端。

### 方式三：AI 开发服

见[快速开始](#快速开始)。脚本会构建服务端，使用当前检出的资源时也会构建客户端。
默认启用 AI 玩家；模型接入、环境变量与调试方法见 [AI-DEVELOPMENT.md](AI-DEVELOPMENT.md)。

### 设定

设定都在 `config.yaml`（每项都有注释，完整说明见[手册第 3 章](docs/手册.md#3-服务端设定-configyaml)）。相对路径以 `config.yaml` 所在的目录为准；
同目录的 `config.local.yaml` 可以盖掉其中的项目，例如本机开发时写一行 `gms: [tester1]`，它不进 git。
对外开放时一定要设定 `tlsCert` / `tlsKey`，否则账号密码是明文。
网页参数：`?debug` 显示帧率、绘制次数与最近 2 分钟和服务端往来的消息数、流量，`?hits` 画出所有点击热区。

</details>

## 项目介绍

- **客户端**：TypeScript + WebGL2，不依赖 npm 与任何框架。8 位图用调色板纹理查色，所以昼夜调色板切换和原版一样平滑；
  画面是 800×600（4:3），按浏览器窗口等比缩放，按屏幕的实际像素渲染（放大、缩小、高分屏都不糊）。
- **服务端**：Go，单进程。每条线路是一个单协程的世界，WebSocket + JSON 协议（`proto/messages.json` 是唯一的定义，两端代码都由它生成）。
  存档用 SQLite（纯 Go 驱动，不需要 cgo），服务端权威：客户端只发意图，服务端校验后广播结果。
- **数据**：`gamedata/` 是原版服务端的地图、NPC、道具、敌人、技能等数据；`assets/` 是从原客户端资源导出的 WebP 图集、动画与 Opus 音频。
- **规模**：1370 张地图、2156 个 NPC、5618 个传送点，原版的战斗、宠物、道具、社交系统都已实现（见下面的"已实现功能"）。
- **AI 居民**：服务端按地图、任务阶段、战力与物品选择行动，用原生规则走路、战斗、交易和做任务；接入模型（ChatGPT、Claude 或本机模型）后，
  NPC 可以自由交谈、陪玩可以听队长的战术。没有模型时由规则驱动。详见 [AI-DEVELOPMENT.md](AI-DEVELOPMENT.md)。

不兼容原版的线路协议，也不兼容原版 Windows 客户端。本项目仅供学习与研究。

## 开发流程

[协作规则](AGENTS.md) · [居民与模型接入](AI-DEVELOPMENT.md) · [研究看板](ops/dashboard/README.md)

<details>
<summary>分支、提交与持续集成</summary>

协作规则以 [AGENTS.md](AGENTS.md) 为准，摘要如下：

1. **先有工单**：在 [Issues](https://github.com/adwasd-dvd/stoneage-web/issues) 找到或新开一个，写清证据、范围和验收条件，开发与测试过程中持续更新。
2. **主题分支**：从最新的 `origin/ai-game` 开独立的 worktree，分支名 `issue-<编号>/<主题>`。
3. **PR 指向 `ai-game`**，在说明里链接工单；叠在别的 PR 上时写明父 PR。改 `main` 要单独说明。
4. **标签**：`agent:claude` / `agent:codex` 表示谁认领；`needs-review:codex` / `needs-review:claude` 请另一方交叉评审；`needs-owner` 等所有者决定。
5. **写明验证层级**：本地测试、隔离回放、候选二进制、已部署、实服验证要分开写。实服有真人在线时不重启。
6. 提交前在 `server/` 下跑 `go vet ./...` 与 `go test ./...`，并运行 `bash scripts/check-secrets.sh`。

CI：指向 `ai-game` / `main` 的 PR 会跑密钥检查（`.github/workflows/check-secrets.yml`）；推送 `v*` 标签会测试、构建并发布（`.github/workflows/release.yml`）。

</details>

## 研究报告

AI 居民的研究记录在工单里，只公开聚合数据：

| 工单 | 内容 |
|---|---|
| [#6](https://github.com/adwasd-dvd/stoneage-web/issues/6) | 总览，每六小时更新 |
| [#7](https://github.com/adwasd-dvd/stoneage-web/issues/7) | 方法与实验 |
| [#8](https://github.com/adwasd-dvd/stoneage-web/issues/8) | 经济 |
| [#9](https://github.com/adwasd-dvd/stoneage-web/issues/9) | 生态 |

## 不要提交密钥

<details>
<summary>提交前检查与密钥保护</summary>

仓库是公开的，提交前请确认没有密钥、令牌、私人对话、原始存档或主机信息。

- **模型密钥只放在环境变量或仓库外的本机文件**：Claude 用环境变量 `ANTHROPIC_API_KEY`；ChatGPT 授权会话默认存在用户设定目录
  （Linux 是 `~/.config/stoneage-ai/`），也可以用 `STONEAGE_AI_SESSION_FILE` / `STONEAGE_AI_TOKEN_FILE` 指向本机文件。
- **本机设定写进 `config.local.yaml` 或 `.local/`**，TLS 证书与私钥放在仓库外，`config.yaml` 里只写路径。
- `.gitignore` 已排除 `.env*`、`*.pem`、`*.key`、`secrets*`、`config.local.yaml`、`.local/` 与 SQLite 存档（`*.db` 等）。
- `bash scripts/check-secrets.sh` 扫描已加入 git 的文件，找常见的密钥格式、私钥和本机绝对路径（如 `/home/<用户>/`），只报位置、不显示内容；
  PR 上也会自动运行。确认是测试占位等误报时，在 `scripts/check-secrets.allow` 加一行允许规则并写明理由。
  退出码 0 表示未发现、1 表示发现疑似问题、2 表示扫描本身出错（同样算失败）；`bash scripts/check-secrets-test.sh` 是它的回归测试，CI 里一起跑。
- 文档、工单和 PR 里不写主机名、用户名和本机绝对路径，用 `<主机>` 之类的占位。
- 万一提交了密钥：**先作废或轮换密钥**，再从仓库删除。删除提交不能消除公开历史里的副本。

</details>

## 文件目录说明

<details>
<summary>查看仓库各目录的用途</summary>

```
AGENTS.md        开发与研究的协作规则
AI-DEVELOPMENT.md AI 开发服与 AI 居民说明
run-ai-dev.sh    启动 AI 开发服（数据与设定放在 .local/，不进 git）
assets/          从原客户端导出的资源：WebP 图集页、图像清单、动画 JSON、地图图号表、调色板、Opus 音频（约 0.9 GB），
                 以及打包好的资源索引 index.bin.gz（server/tools/assetindex 产生）
gamedata/        原版服务端数据：map/（LS2MAP 地图、通行、传送点）、npc/（NPC 摆放与参数）、item/、battle/、ride/、question.txt
proto/           messages.json：唯一的协议定义
server/          Go 服务端
  cmd/saserver     入口：同一个端口提供 WebSocket（/ws）、资源（/assets/）与客户端页面；AI 模型接入与 --ai-* 命令
  internal/activities 原生任务流程、路线与居民任务脚本（flows.json 等）
  internal/data    读取 gamedata
  internal/store   SQLite 存储（Store 接口，可以换成别的数据库）
  internal/world   世界：移动与视野、聊天、NPC、战斗流程、道具、宠物、组队、交易、邮件、家族、庄园、AI 玩家与居民（ai_*.go、assist_*.go）
  internal/battle  回合制战斗规则（纯逻辑，可注入随机数）
  internal/server  WebSocket 会话：登录 → 选线路 → 角色 → 世界
  internal/siwc    ChatGPT 账号授权（登录、会话保存与续期）
  tests/           协议层的集成测试
  tools/protogen   由 messages.json 生成 Go 与 TypeScript 代码
  tools/assetindex 把图像清单与动画打包成 assets/index.bin.gz（资源重新导出后在 server 下 go run ./tools/assetindex）
  tools/gmsvcheck  核对发布候选的原版回归测试是否都跑过并通过
  tools/gmsvref    按关键字并列检索 GMSV 参考源码、参考数据与本服实现（见 AI-DEVELOPMENT.md）
  tools/script2import, releaseaudit, replay  社区脚本导入、发布源码核对、存档回放的辅助工具
client/          浏览器客户端
  src/             TypeScript 源码（proto.gen.ts 是生成的）
  build.mjs        去掉类型输出到 dist/
  index.html       只有画布，界面全部画在 WebGL 画布与 2D 覆盖层上
  test/            点击移动路线的单元测试（node client/test/route.test.ts）
ops/dashboard/   只读的研究看板（Python 标准库，默认监听本机 8802）
docs/            使用手册与截图
scripts/         仓库检查脚本（check-secrets.sh 及回归测试 check-secrets-test.sh）
bin/             编译出的 saserver 与运行时生成的 saserver.db（不进 git）
config.yaml      服务端设定（config.local.yaml 是本机覆盖，不进 git）
```

</details>

## 已实现功能

<details>
<summary>地图、战斗、宠物与社交等基础功能</summary>

- **登录前**：原版风格的账号登录、大区与线路选择、角色选择、三步建角（形象与颜色 → 名字、长相、点数、属性 → 出身地），建角规则照原服务端。
- **地图与移动**：原版地图与通行规则、传送点、昼夜调色板、多人同屏与移动同步、点击移动（原版 getRouteMap）、跟随模式、世界地图；伊甸大陆等区域的 NPC、地图、遇敌与道具由石器 8.0 的数据补全（不含私服内容）。
- **聊天**：附近（原版的音量与 `!` 范围、悄悄话）、队伍、家族、世界频道，文字颜色、头顶气泡。
- **NPC**：村民、告示牌、护士、传送员（免费 / 付费 / 门票 / 暗语 / 条件）、万事通、记录点、按时间出现的人、道具店与寄放店、传言板、
  美容师、占卜师、猜拳道场、猜谜、道具兑换、麦克风、看动作的人、任务交换（340 个）、战斗 NPC（道场、魔王、守门的敌人）、宠物店、宠物技能店、
  骑乘训练师、决斗强者表、家族管理员、家族留言版、家族银行、庄园的秘书与小护士、长毛象巴士与加美航空（沿路线连续走动、乘客跟着走，速度由 `rules.busStep` 调）、
  庄园争夺战与家族 PK 场的踢馆登记人 / 场地预约人 / 对战向导 / 召唤员 / 服务员。
- **转生**：漆黑的洞窟地下 20 楼的精灵王，人物 1～6 转（守护兽、条件、重算基本状态、清任务旗标、送转生宠物）与宠物转生（玛蕾菲雅，最多 2 次），照原版 npc_transmigration.c；跟放在地上的宠物说话（玛蕾菲雅靠这个把等级上限从 10 一段段提到 79，pet_event.c PET_Talkfunc）；溜宠（宠物项圈 / 玛蕾菲雅的项链让宠物跟着走）；转生过的人装备道具不看等级。
- **免遇敌装备**：太阳神的首饰（特定楼层不遇敌）、月亮首饰与星星之守护（降低遇敌率），照原版 ITEM_equipNoenemy / ITEM_randEnemyEquip。
- **战斗**：遇敌、回合制指令、速度排序、闪避 / 会心 / 防御 / 属性相克 / 反击 / 连击 / 偷袭 / 守护、异常状态、敌人 AI 与几十种宠物技能、
  咒术与攻击魔法、战斗道具与变身、捕捉、换宠物、骑宠作战与落马、经验与升级加点、战利品、结果窗口、自动战斗（原版 AI 模式与设定窗口）。
- **道具**：9 个装备位 + 3 页道具栏、装备加成、各种使用道具、地上的道具与石币、耐久与磨损、改名笔、拼图、宠物道具栏、
  宠物的加工 / 料理 / 精炼 / 修复 / 镶宝石、寄放。
- **宠物**：宠物栏与宠物窗口、待命与出战、忠诚度与听话、升级成长、改名、丢出、骑宠（原版的骑乘对照表、证书骑宠；庄园骑宠改成用庄园的骑乘书学会就能骑）、宠物图鉴。
- **社交**：组队（跟随、组队战斗、求援加入、观战、状态窗口的队伍页与踢人）、交易、摆摊（标价卖道具与宠物、摊位名显示在头上、面向店家购买）、名片与邮件、宠物邮件、决斗与 DP、动作（15 种）。
- **家族与庄园**：成立 / 申请 / 审核 / 踢人 / 退出 / 解散、族长让位、家族频道与族长广播、布告栏（成员、留言、强者表、据点）、家族银行（个人帐户与共同帐户）、守护兽、冒险与饲育声望、个人与家族气势、申请庄园、庄园的门与专属店、邀请函与骑乘同意书、庄园税、
  庄园争夺战（踢馆、进场、家族间决斗、判胜与庄园易主）与家族 PK 场（预约、接受挑战、生存战 / 打飞战）、守护精灵的咒术省 MP。
- **菜单**：状态窗口、道具窗口、宠物窗口、世界地图、名片与邮件、动作窗口、系统菜单（回记录点、登出、聊天 / 音乐 / 音效 / 滑鼠设定）、画面上方的按钮与游戏设定。
- **声音**：照原版的声音表与规则——地图上的背景音乐记号换曲（淡出后从头播）、战斗与头目的音乐、抓到宠物的音乐、环境音（随时段变化）、
  动画里的音效、挨打按武器种类的声音、界面的点击与开关窗口声；音量、每首各自的节奏、立体声 / 单声道、关闭声音。

</details>

## 额外新功能

<details>
<summary>查看扩展功能、快捷键与管理工具</summary>

和原版不一样、为网页版另加或改进的地方：

- **浏览器即开即玩**：不用安装客户端，画面按窗口大小等比缩放、不出卷轴；进登录画面前的加载画面先读资源索引（4.8 MB）、把界面用的图预先传进显存，其余资源按需加载，显存有上限、久没用的先释放；图集用无损 WebP、音频用 Opus。
- **登录页直接注册账号**（原版要到官网注册），注册时填安全码，忘记密码可以在登录页用安全码找回；密码与安全码在客户端算成 MD5 再送，服务端只存、只比对 MD5。
- **任务栏常驻**在画面最下方（原版要把鼠标移到底部才升起）。
- **升级加点可以按住**：状态窗口的 ▲ 钮按住不放会连续加点，越按越快（原版只能一下一下点）。
- **道具说明多一行"实际"能力值**：道具产生时各项在范围内随机，原版的说明只写固定值。
- **宠物扩展资料**：宠物窗口的一览页滑鼠停在名字上、或在详细资料页，右边列出档次、成长率（与这种宠物的标准成长率）、
  预计与实际的每级成长（攻防敏血，实际比预计好绿字、差红字）、1 级时的推算数值、抗性、会心 / 反击、忠诚变动值、魔法熟练度；
  第一行写这只能不能骑：不能骑 / 可以骑乘 / 可骑但还缺什么（骑乘课程、忠诚度、等级差、骑乘书、人物颜色）。宠物转生次数不影响骑乘资格。
- **世界地图**（Ctrl+M / 任务栏"地图"）：取代原版 54×54 格的小自动地图。整层看过的区域一次看完，左边列出去过的楼层、点一下就看那一层（没去过的层不显示）；
  缩放（每格 2..16 像素）、按住拖动、"全图"、"回到自己"；等角菱形画法，物件按占地铺开、传送点发光、玩家 / NPC / 自己与画面范围都有记号。
- **任务查询与追踪**：画面上方的"任务查询"钮列出进行中与已完成的任务（原版 jobdaily.txt 的清单，加上用道具记进度的 JOT 巡回全岛），每项附"找哪个 NPC、在哪一层"的提示；
  打勾的任务显示在地图右上角，接到 / 完成任务时聊天栏提示并自动追踪 / 取消追踪。
- **经验共享**（`config.yaml` 的 `rules.shareExp`，预设开着）：战斗结束时还在场的人物、出战宠物、骑宠都拿一样多的经验（打倒的敌人全部加起来，
  按三者里最低的等级折算），不再是谁打倒谁拿；关掉就回到原版的分配。经验、战利品、遇敌的倍率、宠物倒下是否掉成长（`rules.petDeathLoss`）等也都能在 `rules` 里调。
- **自动遇敌**（战斗设定 → 基本）：在原地两格之间来回走引来敌人，配合自动战斗 / 快速战斗就能挂机练级；手动移动、换地图或耐久力太低时自动停止。
- **旧存档自动换算**：v0.2.1 起经验改回原版的按级累计（以前错当成累计值），第一次开机会把人物与宠物的经验换算过来。
- **角色位可调**：`config.yaml` 的 `maxChars` 超过 2 时，选人物画面可以翻页。
- **快速战斗**（战斗设定 → 基本）：遇敌后不切到战斗画面，每回合照"战斗设定"马上下指令、不播动画，整场一瞬间打完，经验与战利品写在聊天栏。
- **设定存在浏览器**：聊天 / 音效 / 滑鼠设定、自动战斗设定、战斗中记住的按钮、看过的地图格子与去过的楼层、邮件历史、宠物图鉴。
- **一个进程跑多条线路**，账号和角色共用；家族资料所有线路共用（原版要另一台帐号服务器）。
- **丢出的道具放在地上**：原版这台服务端缺了对应的 Lua 脚本，丢道具会直接消失，这里照它本来的设计放到地上可以捡回。
- **智能自动战斗**：自动战斗不再是原版那套固定顺序的 AI，而是按预计的伤害决定先补谁的血、复活、解状态，
  集中打得倒的与最凶的敌人，宠物不去补刀主人已经打得倒的，打不过就逃（头目战不逃）；会记住每种敌人与每个技能的实际伤害，越打越准。
  "战斗设定"窗口（系统窗口里唯一的战斗项目，分 基本 / 人物 / 宠物 / 其他 四页，每一项都有说明）可以设定人物与宠物第一回合、之后每回合固定做什么
  （普通攻击、防御、某个精灵或宠物技能，对象可选自己、宠物 / 主人、敌人、全体等），没有紧急的事时就照做。
- **流量压缩**：WebSocket 开 permessage-deflate（服务端送来的资料约省 77%），客户端脚本与资料 JSON 用 gzip 送（首次载入少约 750 KB）；消息省略零值栏位，地图资料按版本存在浏览器（IndexedDB），去过的地方再来不再下载。
- **连线防护**：登录 / 注册按来源 IP 与账号限速（连错 5 次锁 1 分钟、每次加倍），同时查密码的连线数有上限，密码至少 8 位（客户端检查）；
  GM 的账号名保留给管理员；每条指令都有崩溃保护，玩家送来的怪资料最多作废那一次指令，不会让服务端停掉。
- **GM 指令选单**：`config.yaml` 的 `gms` 列出的账号上线后，系统窗口多一个"GM 指令"，分成移动、角色、物品、宠物、战斗、其他、管理几页：
  传送、回村子、找人 / 叫人、现在位置、等级、经验、可分配点数、四项状态、属性、魅力、DP、转生次数与实际转生、运气、耐久力 / 气力、回满、
  给道具（从全部道具里搜寻挑选）、送道具给别人、修好装备、家族银行存款、清空道具栏、石币、声望、给宠物（从全部敌人里挑）、宠物等级、
  宠物忠诚、教宠物技能（从全部技能里挑）、宠物改名、宠物档次、删除宠物、骑乘等级、遇敌 / 不遇敌、任务旗标、家族资料、在线玩家、查看玩家、
  禁言、公告、踢人。挑道具、宠物、技能、玩家时，滑鼠停在清单上就在右边显示它的图（宠物会动）与详细资料；
  每个指令执行后在聊天栏有提示，"记录"分页列出执行过的指令与结果。


  选单与清单由服务端只发给 GM，别的玩家看不到，送指令服务端也不执行；另有网页调试参数（`?debug`、`?hits`）。

</details>

## 未实现功能

- **家族**：家族徽章（图不在资源里）；庄园争夺战的挑战资格先到先得（原版按气势排名）、对战在约战的那条线路上打。
- **声音的少数细节**：合成动画与打飞等几个特效音还没接上；Safari 有些版本放不了 Ogg Opus。
- **NPC 走动**：只有巴士 / 飞机会走；原版村民本来不走。
- **菜单**：称号（私服道具，已移除）、聊天设定的快捷语；摆摊只有石币摊位（原版另有声望 / 积分摊位）。
- **其他**：合成经验（私服的评定能力用）；角色与建筑的遮挡是近似判断；战斗背景只有 20×20 的版本（原版 800×600 用 33×33）。

## Credits

- 《石器时代》（Stone Age）的美术、音乐、游戏数据与原始程序的版权属于原权利人。本仓库里的 `assets/` 与 `gamedata/` 取自原版客户端与服务端，
  只用于学习与研究，请勿用于商业用途。
- 游戏规则参照流传的原版服务端源码（gmsv / saac）与原版客户端源码（VER25_RELEASE），这些源码不包含在本仓库里。
- 服务端用到的开源库：[coder/websocket](https://github.com/coder/websocket)、[modernc.org/sqlite](https://gitlab.com/cznic/sqlite)、
  [golang.org/x/text](https://pkg.go.dev/golang.org/x/text)（GBK 解码）。
- 资源导出用到 [libwebp](https://developers.google.com/speed/webp)（cwebp）与 [FFmpeg](https://ffmpeg.org/)（Opus 编码）。
- 字体使用系统自带的宋体（SimSun / NSimSun）。
