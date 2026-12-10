# 石器时代看板（8802）

只读看板，展示游戏服居民、训练存档、互动记录和开发记录。默认只监听回环地址，对外访问由宿主机另行转发。

## 运行

```bash
python3 ops/dashboard/server.py --port 8802 --root <游戏服所在的检出目录>
```

- `--root`：其下的 `.local/` 存放游戏服数据库（`saserver-ai.db`）、训练运行目录（`.local/simulation/`）和数据文件。也可以用环境变量 `STONEAGE_ROOT` 指定。都不提供时，按本文件所在位置推断：在 `<检出>/.local/ops/dashboard/` 下运行时用 `<检出>`，在仓库 `ops/dashboard/` 下运行时用仓库根目录。
- 主机容量信息来自 `<root>/.local/simulation/host_resources.py`（属于模拟流水线，未纳入版本管理）。文件不存在时，容量一栏为空。
- `--dump` 把当前快照以 JSON 输出到标准输出，然后退出。

## 数据访问

- 游戏服数据库只读打开（`mode=ro`），不写入。
- HTTP 只接受 GET 和 HEAD，只开放快照 API、居民论坛 API（`/api/bbs`）和静态文件。
- 居民论坛只读：读取 `kv` 表中 `bbs:post:*` 的结构化帖子，在服务端写成中文；页面不提供发帖。
- 真人玩家的聊天和凭证不纳入看板。

## 测试

```bash
cd ops/dashboard && python3 -m unittest test_dashboard
```

`test_snapshot_and_source_rules` 需要本机训练存档数据（`STONEAGE_ROOT/.local/simulation`），没有数据时会跳过。

## 部署

线上从固定发布目录运行，不直接从开发 worktree 或模拟目录运行（见 #525）。切换服务属于影响线上的操作，需要按协作约定交叉核对，并由所有者批准。
