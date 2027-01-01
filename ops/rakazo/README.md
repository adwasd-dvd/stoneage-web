# NPC 交接核对

用于 #2493 下的 #53 和 #2799。只读取输入，不发消息、不转卡、不解压到磁盘。接手前先读原卡及在途请求。游戏验收、独审和发布另核。

## 多条消息指向同一件工作

在本席将原生 board_tickets 翻完所有页后返回的 tickets 数组与本空间五席 ID 到角色名的 people 映射组成 JSON 对象，交给下列命令。只需保留 ref、id、status、assigneeBotId、archivedAt 和 updatedAt。不要送入私信、令牌或附件正文。

    python3 -IB sa_route.py inbox PM < 本席快照.json

先查本人待收件，再查待接与在做。总卡用于协调，等待项只有依赖变化才处理。相同快照去重，冲突则重读。原有在途不取消，旧消息到达先核原卡，已处理就结束。

## 一次交接

    python3 -IB sa_route.py 21 deliver "$交件完整头" "$原单最新头" DEV-02 doing clear

阶段用 deliver 交件，fix 退修，accept 核文件。版本为完整 Git ID 或 SHA256。history 取 pending 已投、handled 已处理、unknown 待核。只有核过同版本同阶段没有在途、未完成且下一席能接时才填 clear。该信息由调用者提供，不能猜测。

只有 TRANSFER_ONCE 建议交给下一席。原席再核原卡、原单、本人身份和占用，变化即停。用工作室 ticket_update 在原卡一次更新负责人和状态，回读确认，不双发。RAK-18 总卡始终留给 PM。工具不授予权限。

## 完整文件核收

    python3 -IB sa_route.py 22 accept "$文件摘要" "$原单当前文件摘要" PM blocked pending --zip "$包摘要" "$包字节" "$文件名" "$文件摘要" "$文件字节"

只对授权单文件 ZIP 使用。默认在本人 attachments 目录按外包长度及 SHA256 查找。可用 --folder 指定本席已获准的收件目录。包与文件均限 4 MiB。只读正常单文件，压缩包不带目录、注释及链接。MATCH 只代表内容吻合。MISSING 时核原投递和本席可见性，已有投递不要重发。INVALID 时停用。若平台尚未将附件放到本席，按原有权限查原交件索引；不借其他身份查文件。

## 验证

在本目录执行 python3 -B -m unittest -v test_sa_route。

## 仅隔离验证的 Rakazo 0.42.0 首轮调度试验

针对同席的卡片可跳过对话排队又占住后续收件的问题。两份输入均按摘要匹配，worker_patch.py 从标准输入读单文件，向标准输出写转换结果。不会改安装目录。部署前需在独立构建中同步检查以下两个输入。

- packages/adapters/src/runs/lifecycle/chat-wait.ts
- packages/db/src/threads/thread-steering.ts

在本目录用 Node 24 运行 node test_worker_patch.mjs，标准输入传原版 chat-wait.ts。该测试只覆盖模拟的工作进程依赖和查询条件。thread-steering.ts 用 node test_steering.mjs 从标准输入核人工优先的条件。

仅在隔离构建中用 RAKAZO_FAIR_TICKET_BOTS 指定试验工位 ID，逗号分隔，空值默认不变，API 和所有执行进程需一致。首轮卡片进入原有对话锁，已有未启动的同事消息和卡片按创建顺序，取消和完成时唤醒下一项。仅将无尝试、无重试的首次等待纳入提前唤醒。真人优先，等待人工答复和后台例程沿原规则。已开始的任务不抢占。

覆盖范围仅限接单和唤醒。长任务仍可能占用会话，文件仍需核收。不得把两类任务的串行回放当作吞吐改善。上线前需真实 PostgreSQL 并发验收，含同毫秒竞争、队列取消、客户端与 API 一致、延后重试、人工插入和进程失联，另需对照两类排队时长、重复交件和净交付量。无改善时保留原实现。此试验不包含服务切换或部署许可。

## 隔离 PostgreSQL 竞争回归

在已缓存脚本指定的两份镜像、可使用本机 Docker 的隔离环境，从本目录执行以下命令。缺镜像即停。

    bash test_queue_pg.sh /path/to/rakazo/packages/adapters/src/runs/lifecycle/chat-wait.ts

以临时内存库、合成行和应用镜像内的 Prisma 客户端运行。数据库只在独立网络命名空间的回环上接受连接，测试容器共用该命名空间，不挂载主机数据。测试按线程先锁行，再用转换后的 claimWaitsForChat 构造 Prisma 条件。24 组同刻双请求交换争锁顺序，核首轮、取消、真人优先、等待重试隔离和未启用工位的旧行为。脚本退出时只停止自己启动的临时库。

该回归只模拟实际数据表中相关字段，替代了任务发布器、群交接解析和部分运行时依赖。它不覆盖完整应用构建、多执行器失联恢复、真实消息交付或生产吞吐。不能凭该测试切换服务。

## #2493 工作室排队回放与交接

**停止推广 #2806 的全串行试验。** 两个脚本只用于离线回归。不要把单个转换结果放进构建，不要设置试验席。继续沿用原版调度。上线工作室服务须另行核准。

在已授权的只读会话中，用本地管道执行下面的命令，截止时间用 UTC。逐条数据不离开主机。

    set -o pipefail
    psql -XqAt -v ON_ERROR_STOP=1 -v cutoff="2027-01-01 03:45:00" -f queue_sample.sql | python3 -IB queue_replay.py

前六小时预热，之后两个 24 小时分列。排除时间缺失、未完和失败任务，单列排除总数。按席位、日序、触发类型输出件数、平均等待秒、P90、最长等待、相邻同请求可合并的上限数。

- observed 为实测。fifo 模拟同事消息先进先出，排队时让出实际发生的其他同会话占用期。serial 额外把卡片放进该队。两者固定真人实际到达与执行，不估真人受影响程度。模型省略抢占、唤醒时延和失败重试，回放只和同模型比，不能当作实测收益。serial_regressions 有任何项目就保留原版，空表也不代表允许部署。
- batch 按同一原始消息而非同一回合算上限，分别假设省 0、30、60 秒，至多节省该项耗时的四分之一。实际交件还要区分作者、版本、工单和阶段，不能据此合并历史消息。

### 原席交付前

同一请求下已经完成的多条被动结果可使用 receipt_plan.py，按输入顺序保留每条索引，一次最多四项。不同请求、原席、接收人、版本、卡号、工单或阶段分开。只处理当前已齐的材料，无需等下一项。每条须有独立可核的证据，不能把一项成功当作全部通过。

    python3 -IB receipt_plan.py <<'JSON'
    [{"sender":"DEV-01","receiver":"PM","request":"r1","issue":"2799","card":"RAK-20","head":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee","stage":"precheck","evidence":"123","part":"tree","kind":"complete"}]
    JSON

仅 complete 参与分组。文件、失败、求助、审批、资源释放、接棒、撤回和新指令均单送。冲突只核原号，不丢回执。工具不产生授权、不自动发送、不代替原席核验。若来件本身需要 PM 动作，应明确首个实际动作和恢复条件。没有动作时不再为确认收到而发起新请求。
