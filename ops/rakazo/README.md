# NPC 交接核对

用于 #2493 下的 #53 和 #2799。只读取输入，不发消息、不转卡、不解压到磁盘。接手前先读原卡及在途请求。游戏验收、独审和发布另核。

## 多条消息指向同一件工作

在本席将原生 board_tickets 返回的 tickets 数组与本空间五席 ID 到角色名的 people 映射组成 JSON 对象，交给下列命令。只需保留 number、ref、id、status、assigneeBotId、archivedAt 和 updatedAt。不要送入私信、令牌或附件正文。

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
