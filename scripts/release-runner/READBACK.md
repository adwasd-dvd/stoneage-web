# #2705 隔离查回适配（默认禁用）

接续 [PM 范围](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8048445155)、[只读接口表](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8040000831)与 #2714。#2706 draft-6 仅参照，不导入、不改。没有命令行、网络、真实身份认证、安装、触发器、部署或回退动作。

## 已可调用（仅本机夹具）

从 `scripts/release-runner/` 导入 `ledger.Request`、`ledger.sandbox` 与 `readback.read_receipt`。`read_receipt(session, Request(target,batch,sha,artifact_sha256)) -> Readback` 只调既有 `session.query`。`sandbox()` 是临时库；默认 session 禁用，测试显式用 `enabled=True, role=Role.OBSERVER`。不得接受请求提供的角色、数据库路径、命令、环境、时钟、凭据或证据。查询不创建作业、不写更正、不解冻；原台账仍是历史来源，不根据序号或观察值猜事实。`release_authorized` 始终 `False`。

| 读回状态 | 含义 |
| --- | --- |
| `query-refused` | 禁用、无假角色、参数坏、原批绑定冲突；固定查询拒因，不是发布拒绝或已证零次。 |
| `not-found` | 本次精确查无记录；不是未执行证明。 |
| `outcome-unknown` | 台账不可读、仍是意图或当前事实失效/不能识别。不能重做，查同一请求。 |
| `synthetic-zero` / `synthetic-verified` / `synthetic-rolled-back` | 当前夹具事实分别为零次未动、一次候选、一次且回旧；绝非宿主事实或外部核验。 |

`original_kind` 是历史回执类别，不能代替现态；`switches` / `destination` 缺证为 `None`。`frozen` 为台账全局状态（查无、拒查或不可读为 `None`，不表示未冻结），即便本批仍有合成已验事实也可能为 `True`。`withdrawn` 仅指本批撤效；`has_unverified_observation` 只提示有声明，不输出声明值或证据明细。所有结果都不能用于放行。真实准备成功、已切换待验、外部验讫、回退未证不是此夹具读回所能签发的阶段。健康恢复缺证时本夹具只保留未知，不伪造回退回执。

## 尚缺，只在宿主确认后对接

- **身份与固定动作**：授权端提供经认证、可撤销且目标受限的固定动作与查询身份；服务端读取可信引用，传输与认证方式未证。仅能用原四元组或经认证、同批绑定的查询标识查脱敏回执，不接受任意执行参数。
- **证据及回执连续性**：PM/QA 与安装侧确认三环境、准入证据、逐线清单和持续登录保护、安全落盘及内外部健康。执行结果先独立持久保存，绑定原请求且幂等补登；恢复时必须确认原执行者停稳。未决或证据冲突持久冻结两服，不猜零、不换号重切、不按序号补事实。跨机共锁、掉电、双复核解冻与告警未证。
- **健康失败**：只恢复该批预封存旧程序及配置，验证新进度仍在、旧版本/配置及内外健康后才报已回退；尝试过但任一未证须单列回退未证、继续冻结并告警。真实恢复与 D01–D14 另验；本目录没有生产能力。
- **prepare 不是切换**：`sa.py prepare-7640/5150` 仅隔离准备；同目标/同完整 SHA 的绿准备回执也须再查制品、跳过和当前头，且不能填切换、外验或授权字段。拒绝、未取件、错头或错目标不能转发为发布请求。

```sh
python3 -B -m unittest discover -s scripts/release-runner -v
```

新夹具复用已提交的间隙注入器，在 SQLite 假动作已提交、回执未写时测试健康失败。内存模型核对旧程序、旧配置、新进度和恢复证据；错配置、丢新进度、恢复仍不健康或缺证不得记录回退。没有接实际游戏、宿主或独立观察端。
