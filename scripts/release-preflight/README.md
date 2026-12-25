# #2705 受限发布离线契约（draft-6，未接入）

校验脱敏记录，不读取外部证据、不签发授权、不执行切换或回退。不接入 #2701、宿主、真实锁、服务或定时。以下仅合成数据，引用是有界的不透明编号，不是路径、签名、凭据或可执行内容。

```sh
printf '%s\n' '{"version":"release-preflight-draft-6","request":{"target":"7640","batch":"synthetic-1","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","artifact_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},"receipts":[]}' | python3 -B scripts/release-preflight/preflight.py
python3 -B -m unittest discover -s scripts/release-preflight -v
```

stdin 至多 16 KiB、一个严格 UTF-8 JSON；不接受参数、重复键、任意字段或命令。不回显输入。唯一请求四字段仍为 `target`（`7640`/`5150`）、`batch`、完整 `sha`、`artifact_sha256`。执行入口不得让请求人提供证据。封装固定 `version`、`request`、`receipts`（最多 16 条）；每条回执固定 `request`（同四元组）、`stage`、`at`（UTC Unix 秒，非递减）、`proof`。旧草案回执不得冒充 draft-6。精确字段见 Python 合成夹具、[历史映射](MAPPING.md)和下方逐版差异。

## 状态与证据

- `exit 2 / invalid` 表示结构错或声明矛盾，不是业务拒绝。`exit 0 / consistent` 仅说明所交记录相符，**不等于准入、运行成功或解冻**。`release_authorized` 恒为 `false`。`frozen_targets` 是按记录应冻结的目标，不执行冻结。`recorded_switch_count` 只记录送审事实，未知为 `null`，不得按 0。`admission` 区分 `not-applicable`、`unverified`、`not-met`、`consistent`；`admission_reason` 保留未证或不合格原因；`switch_anomaly` 跟随异常，`resolution` 保留可记的最终核验/恢复结论。
- `prepared` 只记录准备，不以在线人数为条件。核零失败及测试统计，冻住候选配置和前一程序/制品/配置；候选与回退制品摘要相同（不论提交、配置）不能记成合法准备。`window` 是授权端冻结的同批开始/截止（含两端）及独立引用； `null` 可留存，不能切换。准备、试玩验讫、准入都须在窗内，试玩不能晚于准入；恢复不受发布窗口限制。不以本机时钟判历史。
- `checked-not-switched` / `switch-pending-verification` 每次重做准入，共用字段；第二种另有独立 `switch_ref` 和计数 1。每条真实预期线路须精确匹配且采样年龄 **0–10 秒**且不早于上一回执（同秒须独证），人数为整数 0，登录保护有效且会话为 0。先验健康不能替代准入；一次判断中独立证据不得共用引用。本批 `manifest` 及 `latest_head` 精确绑定；主线前进停止旧批后续切换。5150 须另有独立 `preview_manifest`、一致的实际 `preview.request`、运行/健康/外部/体验，以及准入同刻的 `preview.status`。仅 `verified` 合格；后续故障、回退或状态未知时，不得用旧成功准入。
- `rejected` 要求 `facts`、独立 `no_switch_ref` 与一致的 `reason`。明拒未授权 `unauthorized`、已知冲突或冻结 `attempt-conflict`、头错 `wrong-head`、清单其他错配 `manifest-mismatch`、线路/登录不安全 `line-unsafe`、缺有效窗口等必要证据 `missing-evidence`、窗口有效但试玩未证 `preview-unverified`。已冻结拒绝仍输出两服。审批为空 A05、锁状态未知 C07 不是明拒/已知冲突，按缺证。原因码自报不能代替事实，只有结构拒绝不可声称实证。
- `outcome-unknown` 留异常引用及当时准入快照（或 `null`），冻结两服；不得事后补造准入。快照时间在上一回执至本次未知回执之间。时间同秒须有不可变台账顺序的独立 `order_ref`，缺证用 `null`；真实矛盾用异常记录，不干净解冻。未见确定切换时次数为 `null`。`reconciled-not-switched` 带 `switch_count=0`、`switched_at=null`、冻结旧版运行证据、独立未执行证据；此前确知 1 次不能记 0。要把 1 次记为已外部核验，运行独证的 `switched_at` 必须等于当时完整准入快照的时间；无法确认时间或准入事实时，只能留异常并允许必要回退。实际多次可原样记 `switch-anomaly`，不自动消除异常或解冻。准备前失联可在首条未知附带此前独立封存的 `previous_build`，它只供比对旧版恢复，不补准备或准入；详 [draft-4 映射](MAPPING.md#第三轮退修draft-4-字段与状态冻结口径)。缺旧版实证仍冻结，交人工核实，不阻断紧急恢复。
- `externally-verified`、`rolled-back`、`reconciled-not-switched` 校验新/旧版本三元组，分别提交进程、健康、外部、存档进度和对账引用；所有新证据不得复用本批历史引用。`post-verification-fault` 在已核验后追加故障，保留此前成功，冻结并允许新证据回退；`rollback-unverified` 仍冻结。`freeze-released` 仅在合规对账后才能以原对账关联键、授权发布者与 PM 的两份全新独立引用记入；不是解冻指令。从故障、对账或解冻不可回到切换入口。

## draft-5 → draft-6：逐线重采

依据 [#2705 裁定](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8038464757)。请求、状态及拒因码不变；封装 `version` 改 `release-preflight-draft-6`。旧例预期不追改；这是新增条件，不倒算 draft-5 失败。

| 映射 | 新口径 |
|---|---|
| `lines.*.at` | 逐线 `max(紧邻上一回执 at, 本次准入 at−10) ≤ 采样 at ≤ 本次准入 at`，包含边界。第一次准入从准备回执计；未知用 `admission.at`，不用失联/恢复时间。单线旧样换新引用和全线旧样均 `line-unsafe`。 |
| 新 `line_order:{lines:["L1",…],ref:"..."}` | 放在准入事实同层：检查/切换 `proof`、拒绝 `proof.facts`、失联 `proof.admission.facts`。恰好覆盖采样与紧邻上一回执同秒的所有线路，名单不重、不多、不漏；非同秒省略或置 `null`。缺或覆盖不符为 `missing-evidence`，而不是自动把采样移到下一秒。引用不得复用、不得兼任其他证据；尤其不能用 `admission.order_ref` 兼任。结构非法仍 `invalid`。 |
| `admission.order_ref` | 维持 draft-4 的快照与回执同秒顺序约束；与逐线重采是两份不同资格。缺行采样顺序时仍可记录失联、未知次数及双服冻结；只能凭独立零次对账或必要回退，不得补造准入。 |
| `preview.evidence` / `preview.status` | 沿用 draft-5：四证分别在角色、内容、完整试玩请求（含制品）和原时刻均不变时才能复引；允许只沿用其中一项。现态必须每次独立取证。故障后即使新准入证据齐全，同批也不能再次切换。 |

明确拒因优先级不变：授权、冲突、头/清单错配及线路明确不安全等，不被单一顺序缺证覆盖。旧 0/10 秒对照仍通（10 秒边界若也是上条回执同秒，须独证）。外部采样/执行端须独立证明真实全线清单、可信时钟、上条回执之后的重采顺序、准入前采完且登录保护持续；离线只核所给记录的一致性，不能证明换新引用真的重采。用 `test_resampling.py` 复现，QA 自行冻结适配。

## draft-4 → draft-5：Y09 历史引用

除封装 `version` 改为 `release-preflight-draft-5`，不增删字段、状态或拒绝码，保留 [历史 QA 映射](MAPPING.md)。同批所有回执均绑定原请求；同一回执内仍须分证，`reconciliation_ref` 仍只关联已存在的对账记录，不算新证据。

| 字段 | draft-4 | draft-5 |
|---|---|---|
| `authorization`、`risk_gate`、`manifest`、`preview_manifest` | 只核当次准入 | 只允许同一请求、同角色且内容与绑定完全相同的固定文件复引。`authorization.ref` 仅是文件，不表示身份仍有效；撤销、有效期及正式服本批确认每次外部复核。 |
| `preview.evidence` 四证 | 只核当次准入 | 仅同次封存的过程、健康、外部和体验四证各自可复引；比对各自内容、试玩完整请求和 `preview.at`。 |
| `coordination`、`preparation_rechecked`、`latest_head`、`inventory_ref`、`line_status_ref`、`login_protection`、`preview.status` | 未查历史复引 | 每次重新取证，即使同秒且内容未变，引用也必须全新。 |
| 准备、窗口、切换、事件、顺序、恢复、双复核 | 各走原分支校验 | 仅一次性用途；尤其准备/窗口不能充作准入，恢复及复核不能用旧引用。 |

单一历史复用缺陷按 `missing-evidence`：不能声称检查成功或直接切换；业务拒绝另带新 `no_switch_ref`，原有明确拒因优先级不变。未知可保留原事实，记录 `admission=unverified`、次数未知及双服冻结，不能按正常核验解冻。零次可按独立对账与复核规则记录；查实切过可记异常和回退，但保持冻结。缺证保守，不阻断必要的外部恢复。

旧、新合成输入用 `test_reference_history.y09_minimal` 构造：针对旧、新校验器加载各自版本原样运行。若只验证准入变化，最小旧红只改封装 `version`，保留旧引用和预期；正常两段夹具保持固定内容，动态引用换新（`test_receipt_order.snapshot_facts(..., fresh=True)`）。不改 QA 冻结预期。Y09 正常对照与原例之外，定向断言覆盖异常回退不能解冻、回执时刻不倒退、异常次数不减少、非核验结局不能补记核验故障、切换时刻不晚于回执。

## 外部责任（全未实证，不是执行指令）

| 负责方 | 必须另证 |
|---|---|
| 授权执行端与 PM | 授权身份和审批来源、逐批时间窗、由安装清单确认的窗口长度上限与真实时钟（无上限策略或超限则拒绝准入，不限恢复，Y06），真实范围的线路全集，跨服互斥、持久冻结、批次对账后双角色复核。不能用旧证据、客户端、工单替代。 |
| 构建/测试、独审、QA | 可信最新 ai-game 完整 SHA、各目标独立清单与实际制品；同头独审、QA、目标全测及跳过项、隔离制品。不得把本地合成当通过。 |
| 采样和运维 | 空服预查、真实状态原文严格解析、挡新登录后复查连接/选角、保护持续至安全停服存档；只保留脱敏聚合数。配置、数据、备份回读、旧版新进度兼容均需外证。 |
| 台账、独立监测与体验验收 | 同批试玩独证和在线最新状态、真实切换次数（含 0）与时刻、持久去重返回原回执、真实运行/健康/外部/新进度。回退后故障、原核验误报或零次后发现实际切换（Y04/Y05），由工作室执行端持久台账追加原批关联和独立新证，保留旧记录、撤销原健康效力、重冻两服；PM 协调独立复核与恢复，不覆写、不凭旧回执重放。引用需由各来源按目标、批次、阶段、角色唯一绑定；离线核整份所给记录的历史，不证明来源独立、跨批全局唯一、历史完整或台账真实。 |

执行端接口另线确认；仅在获批安装后的授权范围内，由 PM 发起无切换联调、QA 独立留证。单份离线输出是历史结构检查，不是现时健康或解冻证明。不存在已安装、已接通、已切换或已发布的结论。N01–03、二轮外判、D01–D14 隔离故障演练和真实批次另验；两服分别按 #2520、#2347 留证。旧断言与日志是回归证据，不替代同头独审或 QA。
