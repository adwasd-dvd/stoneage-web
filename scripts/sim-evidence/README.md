# 单号模拟离线取证

给一个已经跑完的模拟任务号复核证据（#2705，[范围与验收](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8107523481)）。只读留存文件，不联网、不启动命令、不写盘、不签发。没有接入任何执行端，也不改变发布要求的两份模拟：每次只看一个号，不能合并两个号。

## 试跑

```sh
python3 -B scripts/sim-evidence/sample.py /tmp/sim-sample origins,trio-open      # 只造合成数据
python3 -I -B scripts/sim-evidence/evidence.py /tmp/sim-sample/kept --expect /tmp/sim-sample/expect.json
python3 -B -m unittest discover -s scripts/sim-evidence -v
```

需要 Linux 和 Python 3.11 以上，不需要 Go。

## 输入

留存目录沿用 `simlines.py run --out` 的布局，再放进回执、任务日志和运行时声明：

| 文件 | 内容 |
| --- | --- |
| `receipt.json` | 任务回执原文，字段见下 |
| `summary.json` | 当时 `simlines.py` 写的摘要 |
| `<线名>/test.json` | 完整线日志，只收 `origins`、`trio-open` |
| `task.log` | 任务日志，摘要应等于回执的 `log_sha256` |
| `runtime.json` | 执行端对当时情况的声明，格式见下 |

`receipt.json` 顶层用到 `id sha actor mode pr status exit log_sha256 program_sha256 lines`。`lines` 每条线一个对象，用到 `line status executed stage exit pass fail skip exp_rate seed virtual_seconds log_sha256`，其余字段不看。顶层的 `log_sha256` 是任务日志，线内的是线日志，两个不能互换。线内 `pass` 含父项，比子用例多一个是正常的。

`--expect` 是收件人照原单登记的值，不能放在留存目录里，否则数据就在给自己作证：

```json
{"id": "16 位任务号", "sha": "40 位提交", "actor": "QA", "mode": "sim:1:origins", "pr": 0,
 "task_log_sha256": "…", "program_sha256": "…", "line_log_sha256": {"origins": "…"}, "runtime_sha256": "…"}
```

`runtime_sha256` 可以不写，写了须是执行端在原单公布的 `runtime.json` 摘要。`runtime.json` 只能有这几项：

```json
{"id": "同上", "sha": "同上", "task_log_sha256": "同上", "simlines_sha256": "当时实际所用脚本的摘要",
 "status_source": "simlines.judge", "commit_checked": true}
```

`status_source` 表示回执状态直接取自该脚本对完整日志的判定。`commit_checked` 表示执行端已另行核过被测提交，摘要里 `sha_verified` 为 `false` 时必须有。

## 输出

| 退出码 | `verdict` | 含义 |
| --- | --- | --- |
| 0 | `evidence_complete` | 该有的都在，各处一致，重算通过 |
| 1 | `failed` | 日志完整，重算确认有用例失败 |
| 2 | `invalid` | 互相矛盾、日志无效或输入不合法，原因在 `reasons` 和各线的 `reasons` |
| 3 | `pending` | 有缺件，待证，缺什么在 `pending` |

同时出现时，按 `invalid`、`failed`、`pending` 的顺序取前者。`signed` 恒为 `false`：退出 0 也不等于签验。

三块证据分开写，不互相顶替：

- **`recompute`：本程序现在重算的。** 用摘要固定为 `7bb57483…` 的判读器读完整日志，逐用例给出终态、虚拟秒数和末态，另给合计，并与当时摘要逐项核对：各组的 `group result virtual_seconds last`，以及 `failed`、`skipped` 明细都要与判读器给的相同，裁剪上限也相同（末行 200 字，明细各 5 条）。缺项按矛盾处理，因为这份脚本总会写；真正失败的组没有进度时 `last` 是 `null`，照写就相符。明细只比较，不输出。这里的 `judge_sha256` 是重算所用的版本，不说明当时用的是哪一版。
- **`runtime`：执行端对当时的声明。** 没给是 `missing`；目录里有、登记里没有摘要是 `unanchored`，内容不采信；都对上才是 `declared`，意思仍是“执行端这样说”。
- **`bindings`：各文件与登记值的对应。** `recomputed` 是按原字节重算过；`matched` 是记录里的值相同；测试程序跑完就删，只能是 `recorded_only`；`empty` 是各处虽然一致，但都是空内容的摘要。

任务日志或测试程序的摘要是空内容的摘要时，按缺件处理，`pending` 写 `task_log_empty` 或 `program_empty`，不报齐。线日志照样重算：确认有用例失败的仍是 `failed`，有一处对不上的仍是 `invalid`。

`final_state` 只有 `running`、`done`、`paused`、`stopped`、`other`，没有进度时为 `null`。输出只含固定代码、数字和登记值，不带日志原文、路径和自由文字。

回执除了身份和摘要，还逐线核线名、状态、是否执行、阶段、退出码、过败跳、虚拟秒数、倍率和种子，类型也要相同。结果分三种：

- **矛盾，`invalid`：** 代码以 `receipt_` 开头、`_mismatch` 结尾。重算确认失败，回执却写 `passed` 或退出 0，也在此列；重算得到的失败照样显示在 `recompute` 里。
- **缺项，不报齐：** 回执没有这个字段，记 `receipt_*_missing`。
- **写法不认识，`receipt_status_unknown`：** 重算确认失败，而回执不是 `failed` 加退出 1，也没有说通过。失败结论保留，回执含义待执行端说明。

`bindings.receipt` 相应写 `mismatch`、`partial`、`matched`。其他文件先有矛盾、没有走到判读时，`matched` 只表示身份和摘要相符。缺线日志时，回执只能与摘要对。

身份或摘要有一项不符，就不再判读，也不显示任何结果；某条线的日志换过，那条线不显示结果。目录里的链接、管道和过大的文件一律拒绝。

## 不能说明什么

- 不能证明运行时声明属实，也不能证明登记值抄对了，要由人对照原单。
- 摘要里的编译和运行耗时、内存、`output_sha256` 没有可对的原件，不核。`invalid` 只核有没有，不核原句。
- 任务日志只核字节，格式没有约定，所以不检查它与线日志、摘要在内容上是否一致。
- `receipt.json` 的字段照 [QA 对一份单线通过回执的核对](https://github.com/adwasd-dvd/stoneage-web/issues/2705#issuecomment-8107864205)写。失败、拒跑和双线回执没有实物，格式不同时可能报矛盾或未知，要先看实物再改。本工具还没有拿真实回执跑过。
- 自测只用合成数据，不代表执行端已接入，也不能代替真实任务的签验。

判读器改版后会报 `judge_changed`。先复核新版，再改 `evidence.py` 里的 `JUDGE_SHA256`；自测会检查新版的每句说明都有对应代码。
