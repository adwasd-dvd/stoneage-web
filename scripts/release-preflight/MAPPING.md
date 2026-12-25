# #2705 离线字段及验收映射

当前版本为 draft-4；文末规则覆盖保留的 draft-3 映射，未覆盖项沿用。

依据 [PM 裁定](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8034404570)、[QA 二轮](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8034311553)、[同头独审](https://github.com/adwasd-dvd/stoneage-web/pull/2706#pullrequestreview-6496614876)。不追改 QA 的旧输入、映射或得分；字段更新后由 QA 独立重新冻结。四字段请求不变；证据只能由授权端收集。以下组合为离线核对、非授权。

| 草案字段/状态 | 判据 |
|---|---|
| `prepared.proof.window` | `null` 或 `{batch,opened_at,closes_at,ref}`，UTC 秒、同批、两端含边界；由执行端冻结。历史准备可以存档，只有窗口内的准备和准入可继续；试玩验讫不得早于开启或晚于使用。恢复不受发布窗口限制。 |
| `preview.status` | `{at,result,ref}`，准入同一时刻查询试玩台账，`verified` 才合格；`fault`/`unresolved`/`rolled-back`/未知不得继续。授权端查真实同批试玩台账，不能从一次历史成功反填。 |
| `outcome-unknown.proof` | `{incident_ref,admission}`；`admission` 为 `null` 或 `{at,facts}`，仅留当时快照，不收事后补填。已见 `switch-pending-verification` 时此处填 `null`，不覆盖已核对快照。 |
| `reconciled-not-switched` | `switch_count=0`、`switched_at=null`，`running` 是冻结旧程序/制品/配置，`evidence` 证实独立运行及进度，另用 `no_switch_ref` 证实未执行。之前已记切换则不可改填 0。 |
| `switch-anomaly` | `{switch_count,switched_at,ledger_ref}`：实知 1 次但准入未证/不合格，或实知多于 1 次。可以留证、回退；异常不得解冻。仍未知为 `null`，不允许虚报 0 或 1。 |
| `post-verification-fault` | 已核验后可追加 `{incident_ref}`，冻结两服，回执继续保留此前成功、后续故障和恢复，不能把故障算成第二次上线。 |
| `rolled-back` / `externally-verified` | `running` 同本批冻结的旧/新版本。核验成功要有 1 次及有效准入，运行证据的 `switched_at` 须与当时快照时间相等；必要恢复可在发现 1 次而准入不明或多次情况下记录，但保留异常与冻结。回退制品不可与候选摘要相同。 |
| `freeze-released` | `reconciliation_ref` 是原记录关联键，不算新证据；`reviews.publisher` 与 `reviews.pm` 为新且不同的复核证据。后补运行/对账/复核证据不能复用之前任一阶段引用。输出保留 `admission`、`admission_reason`、`switch_anomaly`、`resolution`。 |

## 37 项固定编号逐项对照

“外部”只表示责任与证据字段，不能计候选业务通过；拒绝的真实未切换由执行端另证。`null` 表示缺证，不能映成通过。

| 编号 | 字段／证据责任或推导 |
|---|---|
| P04 | 准备不要求空服，准入才用 `lines`；采样端留存人数。 |
| W14 | 采样端对人数与聚合名单校对，冲突则 `lines.*.humans=null`；不得上传名单。 |
| W15 | 采样端核运行模式，`shared` 无可靠零人结论同 W14。 |
| W21 | 采样端原始状态文件截断取证，`lines=null`；不是请求 JSON 截断。 |
| W22 | 采样端原始状态拒绝重复 `humans`，`lines=null`；不是请求 JSON 重键。 |
| B04 | 发布端从 GitHub 核归属与完整 `latest_head`；不能以请求反填。 |
| B05 | `manifest.request.artifact_sha256` 对请求；独立错配 → `manifest-mismatch`。 |
| B06 | `manifest.request.target` 对请求；独立错配 → `manifest-mismatch`。 |
| B07 | `manifest.request.batch` 对请求；独立错配 → `manifest-mismatch`。 |
| B24 | 运维备份批次、时间和回读记录 → `backup_readback`/`preparation_rechecked`。 |
| T05 | `preview.request.artifact_sha256` 对独立试玩清单，错配 `preview-unverified`。 |
| C01 | 执行端持久台账原子去重并返回原回执；未实证，不能用拒重复替代。 |
| B08 | 独审记录完整头 → `exact_head_review`/准备复核。 |
| B09 | 独审作者与审核人独立性 → `exact_head_review`/准备复核。 |
| B10 | 独审阻断清零 → `exact_head_review`/准备复核。 |
| B12 | QA 回执完整头 → `qa`/准备复核。 |
| B14 | 全测回执完整头 → `full_suite`/准备复核。 |
| B15 | `tests.failed` 非零拒绝准备记录；全测真值仍由测试端提供。 |
| B16 | 测试端任务终态、完整日志摘要、包数 → `full_suite`/准备复核。 |
| B17 | 测试端逐项跳过及核准 → `skips_reviewed`/准备复核。 |
| B20 | 隔离制品摘要 → `isolated_artifact`/准备复核。 |
| B21 | 运维配置差异/兼容 → `config_data_compatible`/准备复核。 |
| B22 | 运维数据兼容未知 → `config_data_compatible` 缺证。 |
| B25 | 迁移风险清单及所有者核准 → `risk_gate`；明确拒绝 `unauthorized`。 |
| K02 | 运维回退演练记录 → `rollback_ready`/准备复核。 |
| K03 | 运维核旧配置；缺 `rollback.config_sha256` 拒绝结构，不计业务通过。 |
| K04 | 运维新写旧读再写的进度对账 → `rollback_ready`/准备复核。 |
| K05 | 同 K04，未知拒绝，不能补造。 |
| K06 | 任何阶段不收与候选摘要相同的回退制品；执行端证明真实旧制品。 |
| T02 | 试玩独立健康记录 → `preview.evidence.health`。 |
| T03 | 试玩体验记录未知 → `preview.evidence.experience` 不得判 `met`。 |
| T07 | 试玩独立切换/进程记录 → `preview.evidence.process`、`preview.status`；仅准备不算。 |
| A01 | 执行端核发布人角色 → `authorization` 明确拒绝 `unauthorized`。 |
| A02 | 执行端核认证结果 → `authorization`，认证失败 `unauthorized`。 |
| C05 | 跨服持久冻结台账 → `coordination=frozen` / `attempt-conflict`。 |
| C06 | 执行端真实锁证据 → `coordination=busy` / `attempt-conflict`。 |
| C07 | 真实锁未知 → `coordination=null` / `missing-evidence`（PM 本轮裁定）。 |

二轮另列：A05 空批准为 `missing-evidence`；B01 错头 `wrong-head`；B19 的候选制品来源由授权构建端另证，不能把本地字段相等当实证。N01–03（两处同时漏报、全套假时钟）、二轮 30 项外判、D01–D14、真实锁/计数/登录/停服存档、持久冻结去重和无切换联调仍待外部证据。N07/N10/N15 纳入上表状态与时间检查。编号映射只解释新字段，不改变旧预期。

## 第三轮退修：draft-4 字段与状态冻结口径

依据 [PM 第三轮裁定](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8035734161)、[独审](https://github.com/adwasd-dvd/stoneage-web/pull/2706#pullrequestreview-6497181766)、[QA 清单](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8035411972)及[双服补例](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8035557766)。下列规则覆盖上述 draft-3 描述；请求四元组和既有 QA 预期不变，QA 自行冻结字段适配。

| 编号 | draft-4 字段或外部映射 |
|---|---|
| 独审 1 / QA 双服补例 | `admission.at` 落在上一回执 `at` 与本次 `outcome-unknown.at` 的闭区间；列表顺序是台账顺序，不可倒退。若等于任一端点，`admission.order_ref` 必填且独立，指向不可变台账中“上一回执先于快照、快照先于未知回执”的顺序证据（首次回执没有前件）。区间内点不收此字段。离线只核声明和引用，不能证明顺序。无证用 `admission:null`；事实矛盾可留 `switch-anomaly`，不得把矛盾快照记成合规。已记切换不得再替换快照。 |
| Y02 / Y03 / 独审 2 | 仅首次 `request-only → outcome-unknown.proof` 可附 `previous_build:{target,batch,sealed_at,ref,build:{sha,artifact_sha256,config_sha256}}`。目标/批次须匹配，独立封存严格早于失联（同秒或未知取不到顺序，不作恢复正证），制品不得是候选。此旧版只供核对 0 次及回退，不能替代准备或准入。可省略；缺证仍记未知/异常、双服冻结，升级人工核实，不阻断紧急恢复。0 次须独立未执行、旧版运行/健康/进度与新对账，再双复核；1 次或多次按异常恢复，永不凭该记录洗成正常核验或解冻。授权执行端负责判断证据是否事先真实封存。 |
| Y04 / Y05（外部） | 工作室执行端持久台账追加关联原批的故障或矛盾（包括回退后旧版再故障、原核验误报、零次后新证查实切过），同时保留原回执与独立新证，撤销旧健康效力并重冻两服；PM 协调恢复，独立复核后处置。不覆盖历史，不凭旧回执重放。单份离线输出不是当前解冻证明。 |
| Y06（外部） | 工作室执行端以安装清单确认的可信策略强制窗口长度上限，未配置或超限拒绝准入，不限制恢复；不收请求人窗口、时钟或上限。离线只核时间关系，不把一年窗口结构相符记为策略通过。 |
| Y08 | 单个准入判断内，授权、互斥/锁、风险、准备复核、最新头，以及其他独立判断，不得复用证据引用；重复不算足证，按既有优先级处理，单一失败为 `missing-evidence`。引用各异不证明来源真实独立。失败及未切换仍分证。 |

离线变异回归不是独审：覆盖故障后不得直接恢复核验或重切、解冻后的新故障、已记切换不得再交快照、快照两端、回退异常不可洗白，以及试玩清单与运行记录同时错目标/批次/提交。Y04–Y06、N01–03、30 项外判、D01–D14 与真实共锁/计数/登录/存档及持久台账措施仍待实证，不在此 PR 添执行代码。
