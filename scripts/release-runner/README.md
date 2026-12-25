# #2705 隔离发布台账首段（纯合成，禁用）

基线 `ff429eeed5ce66540d040f98511da9f892c043ed`；[首段范围](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8040097640)、[退修裁定](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8040982150)、[R08–R10 冻结](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8041027293)。[#2706 draft-6](https://github.com/adwasd-dvd/stoneage-web/tree/1aed8ae21274966f5096d234eadc31c690ad7c8f/scripts/release-preflight) 仅作契约参照，不导入、不改 #2706 / #2712。本目录不是执行入口，没有真实身份验证、命令、网络、游戏进程、服务、安装脚本或生产适配器。只有测试显式启用的假会话，数据只落测试专用临时目录。

```sh
python3 -B -m unittest discover -s scripts/release-runner -v
```

Python 3.11+ 标准库。所谓“动作”只追加同一临时 SQLite 库的假计数行，不改制品或指针。`Request` 仅含 `target,batch,sha,artifact_sha256`；假角色、时钟、窗口、试玩摘要和故障注入不属于请求，也不构成授权。“验讫”“回退”等均是合成状态。

| 冻结用例 | 台账行为与证据 |
|---|---|
| R01/R02 | `(target,batch)` 唯一，绑定 SHA 与制品；同请求重放原执行回执（未落终态时为意图）、历史和当前状态，不增加动作。换 SHA/制品为 `attempt-conflict`；默认 `disabled`，错角色 `unauthorized`。 |
| R03 | 本机两个进程经 `BEGIN IMMEDIATE` 竞争同库，只有一个获得意图。同批 `verified` 的 7640 按提交与假策略指定的试玩制品独立绑定才准入 5150；缺则 `preview-unverified`，不覆盖真实试玩四证。同批不能换窗口。 |
| R04/R05 | 意图、假动作、原回执分别提交。双服子进程在动作前、动作后、回执后三处退出；前两处重启查询未知，不报 0，保持两服冻结，第三处重放原回执。库异常 `ledger-unavailable`，不重建。 |
| R06/Y04–Y05 | 假观察者用原请求、原序号、新引用追加更正。跨请求、复用引用或时间早于历史最大值为 `missing-evidence`；撤效后头部历史不变，现态未知，两服重冻。 |
| R07/Y06 | 假安装策略限定批次、正窗口上限、含端点；缺/超限/过窗或新请求 `policy=None` 为 `missing-evidence`，不写库。不妨碍查询、重放或原批追加恢复观察，过窗不阻恢复、不自动解冻。 |
| R08 | 意图后、动作前须复查。同批恢复先到或旧批撤效先到，拒绝动作；假动作已提交则不能拿冻结拦截记账。旧批撤效和本批执行回执同时保留，后续两服仍冻。 |
| R09 | 同批观察先到、执行回执迟到分别追加，按提交序号读历史。次数或最终去向不同均追加 `reconciliation-conflict` 指向首条观察，撤效、现态未知。即使一致也保留两服冻结；重启查询和重放返回原回执与当前效力，不重做。 |
| R10 | 仅观察宣称零次或一次回退时，现态仍未知；假动作计数不进入会话历史或判定。正反观察样本均保持冻结。 |

### 读取字段和拒绝留证

- `receipt` 为原已提交执行回执，未收到执行回执时为 `intent`；迟到的执行回执不覆盖观察。`history` 按追加序号记录，两次追加序号才表示先后，迟到回执的假时刻不重写，也不降低后续更正的时间下界。
- `current_switches` / `current_destination` 只来自未撤效的原执行回执，否则 `None`。`Entry.destination` 指事件所写的去向：`candidate`（新版）、`unchanged`（该批零次）、`rollback`（回退）。`health_withdrawn` 为撤效/冲突标记；`frozen` 是两服当前准入冻结，不等于本批执行回执丢失。即使执行回执与观察相符，执行事实仍只是夹具事实，不能自动解冻。
- `observed_switches` / `observed_destination` 仅为首条观察的声明；`observation_verified=False` 表示未核实（无声明均为 `None`）。撤效不会抹掉原声明，不能把该历史值当现态。原作者 R07 `rec.current_switches == count` 是旧口径，同值断言迁至 `rec.observed_switches`，另断言 `current_switches is None`。独立 QA 首跑与原断言留证，不回写旧预期。
- 已有执行回执后再报首次恢复、已有观察后再报相同或相反恢复，均 `attempt-conflict`，不写入或覆盖首报。被拒证据须由调用方另行留存；怀疑首报从 `reconciled-zero` 走 Y05_ZERO、从 `reconciled-rollback` 走 Y04（已执行验讫的撤效走 Y05_HEALTH），用新引用指向原事件。没有凭观察翻写执行事实的路径。
- `Refusal` 不是零次切换证明。已登记后失败只能查原请求，不换号重派。台账只由夹具通过追加接口管理，不证明对管理员防篡改，也没有自动或人工解冻写入路径。

### 未证，不可启用

仅证明本机临时单库进程隔离、重启复读和合成时序。真实动作在库外，仍须证明可信时钟及动作前窗口复查、复查到动作的隔离、原执行者停稳后才可对账、独立可信观察与授权/撤销、双复核持久解冻、跨机共锁、掉电/备份恢复和持久告警。三环境、独立全线清单、选角及在途登录持续保护、安全落盘、制品/内外健康、真实回退保新进度均未证。由 PM 和获授权安装侧核[接口表](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8040000831)；同头独审、QA 离线验收、D01–D14、联调及安装另记，合成自测不授予发布权限。
