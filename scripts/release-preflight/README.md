# #2705 受限发布离线契约（草案，未接入）

只校验脱敏记录的结构与事实间一致性。不读取外部证据、不签发授权、不执行切换或回退，不接入 #2701、宿主、真实锁、服务或定时。以下都是合成数据；引用仅是有界的不透明编号，非路径、签名或可执行内容。

```sh
printf '%s\n' '{"version":"release-preflight-draft-2","request":{"target":"7640","batch":"synthetic-1","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","artifact_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},"receipts":[]}' | python3 -B scripts/release-preflight/preflight.py
python3 -B -m unittest discover -s scripts/release-preflight -v
```

stdin 至多 16 KiB、一个严格 UTF-8 JSON；不接受参数、重复字段、任意字段或命令。不回显原文。唯一请求仍为 `target`（`7640`/`5150`）、`batch`、完整 `sha`、`artifact_sha256`；执行入口不得让提交人写证据。离线封装固定 `version`、`request`、`receipts`；每条回执固定 `request`（同四元组）、`stage`、`at`（UTC Unix 秒，非递减）、`proof`。旧 draft-1 回执不能当作 draft-2 证据。精确键与接线样例见 `preflight.py`、`test_preflight.py`。

## 输出和事实

- `exit 2 / invalid` 是结构错误或声明与事实矛盾，不是业务拒绝；`exit 0 / consistent` 仅指结构与事实相符。输出永远 `release_authorized: false`。`reason` 只在有证据一致的 `rejected` 填写，`recorded_switch_count` 仅统计所交记录，未明且未见切换证据为 `null`，不是 0；不能证明真实切换次数。`frozen_targets` 是记录应冻结的两服，不是实际冻结动作。
- `prepared` 仅验准备记录，与在线人数无关。准备证据引用含同头独审、QA、目标全测/跳过项、隔离制品、配置数据兼容、备份回读和回退包；校验测试统计有执行且零失败，冻结预期配置及上个可回退程序/制品/配置，不推断可信性或套件完整性。
- `checked-not-switched` 是已核对相符但未切换；`switch-pending-verification` 是声称已切换且仍待核验，须额外有切换记录引用。二者均在各自回执时刻重新检查，前一次合格不继承。每条预期线路必须精确匹配且采样年龄在 **0–10 秒（含边界）**、人数为整数零；缺线、多线、未知、重复或未来均不得进入后一阶段。正式另对独立的 `preview_manifest` 与 `preview` 四元组及独立运行、健康、外部和体验检查；试玩制品可以不同于正式制品，但必须符合该批冻结的试玩制品。不得从正式请求反填试玩证据。每服独立核 `manifest` 全四元组和 `latest_head`；主线前进时停止旧批后续切换，不自动换头或回退已健康试玩。
- `rejected` 同时要求 `facts`、`no_switch_ref` 与 `reason`。可空的事实字段显式用 `null`；检查按确定顺序：授权或风险明确拒绝 `unauthorized`、冲突或跨服冻结 `attempt-conflict`、主线/清单提交错 `wrong-head`、清单其他元组错 `manifest-mismatch`、线路/登录保护不安全 `line-unsafe`、试玩未证 `preview-unverified`、其他缺证 `missing-evidence`。完整合格事实不能造出拒绝原因。裸原因不是证据；结构不合法仍只是 `invalid`。
- `outcome-unknown` 或 `rollback-unverified` 带异常引用并冻结 **两服**，不重新切换。后补原批 `externally-verified` 或 `rolled-back` 必须用不同的独立进程、健康、外部、存档/进度及批次对账引用，并核实际运行提交、制品和配置。前者核新制品，后者核冻结的旧制品。对账仍不自动解冻；`freeze-released` 须绑定该对账记录、分别记录授权发布者和 PM 复核引用，保留原始历史。同一记录仍不允许再次切换。

## 外部证据责任（未确认，不是执行指令）

| 字段/行为 | 必须由谁提供和核对 |
| --- | --- |
| `authorization`、`risk_gate`、`manifest`、`latest_head` | 授权发布端读取真实身份、审批风险清单、各服独立冻结清单及 GitHub 最新完整头；工单、客户端和离线输出不得授权。 |
| `prepared`、`preparation_rechecked`、`preview_manifest`、`preview` | 独审/QA、测试和制品流水线提供目标同头证据及全测/跳过；运维独立核配置、数据、备份读回、回退演练；外部探测与体验验收方核试玩实际制品、健康及体验。 |
| `expected_lines`、`inventory_ref`、`lines`、`line_status_ref`、`at`、`login_protection` | 运维从真实配置取全线、可信时钟取末次复核；先预查空服并挡新登录，再复查连接/选角和全线并保护到安全停服；有人不踢人，存档完成单独取证。离线无法发现配置源和采样同时少报，也不验证真实时钟或保护持续性。 |
| `coordination`、`no_switch_ref`、`switch_ref`、`recorded_switch_count` | 授权执行端于跨服共享台账内原子去重互斥；同时冻结两服后续发布，超时只查旧批。相同请求返回旧回执，不同绑定同键冲突；真实次数由独立进程/pointer 记录核对。离线单批检查不实现持久化、去重或并发。 |
| `running`、`evidence`、`freeze-released` | 运维和独立监测者核实际制品/配置、进程、存档新进度、内外健康并做批次对账；恢复通道不等于发布权限，解除须授权发布者与 PM 留痕。失证不解除，不能以重复发布、盲重试或旧档覆盖代替恢复。 |

QA 首轮 [#2705](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8033438442) 不改用例预期。本修订同一线路断言在旧头双服各失败 11、30、单线 11 秒三例；新头同一断言覆盖双服 −1/0/10/11/30/31 与单线陈旧。其余 QA 原判据须按下面映射由 QA 复验，结构相符和外判证据引用不计业务通过。

### QA 编号映射

| 首轮不可表达 | draft-2 / 外部责任 |
| --- | --- |
| P04 | 已准备并不代表空服；保留 `prepared`，有人的线路事实只进入准入检查，不生成切换记录。 |
| W14、W15、W21、W22 | 按原输入逐条映射至 `expected_lines` / `lines` / `at`，真实配置、时钟及采样来源由授权端证明；具体编号的输入形态以 QA 固定映射为准。 |
| B04 | 运行/清单/请求的制品绑定分别核对；以 QA 原用例对应的制品角色为准，未验证即不计通过。 |
| B05 / B06 / B07 | `manifest.request.artifact_sha256` / `target` / `batch` 分别对请求；不能用请求补清单。 |
| B24 | 按 QA 原用例由运维提供制品、配置、数据、备份或回退的对应证据；不从结构接受推定通过。 |
| T05 | 按独立 `preview_manifest.request.artifact_sha256` 核 `preview.request.artifact_sha256`，不从正式请求反填。 |
| C01 | 执行端持久去重并返回原回执；离线只拒绝重复回执或二次切换，不能实证同请求返回原记录。 |

25 个原外判项须引用对应外部证据，不能将 false 变成 true，也不能把结构拒绝计为业务覆盖。编号及原事实以 QA 固定映射为准；没有编号定义不作对应结论。14 个故障演练及无切换联调另核。授权运维先确认既有互斥、只读来源、数据字段与回执，再商定无切换联调；真实 7640、5150 批次各按 #2520、#2347 独立留证，本草案不批准任何批次。
