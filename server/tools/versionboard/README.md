# 8801 版本盘点

跟踪 #1271、#53。离线工具，不接入游戏进程。准备工作区根目录、匹配的封存目录和空的私有输出目录。封存目录内 source 为审核提交的干净归档，pkg 为同版发布包，candidate-h5 为预先逐响应核准的文件。先单独比对实服进程、配置指向、备份清单和下发文件。更换版本须复查 cases.tsv、baseline、页面的快照标记和举例数字。不要用新版本的表格解释旧实服。

在本目录运行，变量 ROOT 指项目根目录，Q 指同版封存目录，D 为自建输出目录。依赖 Python 3.11 以上、对应 Go 工具链、Node、gh 及其已授权的仓库访问。输出仅留本地或提供所有者，勿提交原始源码、资源、清单、运行数据和内部工单信息。

```bash
umask 077
mkdir -p "$D"
gh api --paginate 'repos/adwasd-dvd/stoneage-web/issues?state=all&per_page=100' --jq '.[] | select(.pull_request==null)|[.number,.state,.title,.updated_at]|@json' > "$D/issues.jsonl"
bash collect.sh "$ROOT" "$Q" "$D"
bash verify.sh "$ROOT" "$Q" "$D"
python3 inventory.py "$ROOT" "$Q" "$D"
python3 check.py "$D"
```

打开 8801-P0.html，使用支持 DecompressionStream 的浏览器。ZIP 可用电子表格查看。工具拒绝不匹配的封存摘要，运行前仍需保证输入来自可信快照，运行后按原单回核事实。手工验收选择 P2、道具中仅参考表、2.5 脚本中仅带路、居民测试搜索 Abu、重置、窄屏展示。

## 范围与限制

- 依据 GMSV 的 function.c、include/version.h、lssproto_serv.h，原客户端的 systeminc/version.h、lssproto_cli.h，参考和实际数据读取规则。原版文件保留在本机。声明文本包含禁用分支，源码符号是正则候选。脚本版本来自旧目录，功能以历史专题和验证顺序归组。标注跨版的候选由后续验收逐项归类。
- 游戏定义按 #1253 的 gmsvgaps.runtimeGame 隔离重建，渔村和职业两套叠加均使用参考包。Go 测试 overlay 只读游戏包并写出索引，无需账号或数据库。道具采用 catalogDiff 比较所选字段；模板和技能另按编号比名称和关联列。地图只比 LS2MAP 编号与显示名，日志只比名称和状态，敌人比模板，模板比形象，技能比回调。文本行和重建表可能受覆盖及重复影响。仅参考表不证明缺玩法。
- 交换槽报告每一个字段候选，未模拟条件。技能书空池与组合技可能重叠。petskilldiff 独立扫描基础包，按名称和形象匹配，来源不含额外居民交换。动画只看同号文件。网页协议按声明统计。居民符号按文件名估算，可能包含共享代码或遗漏通用实现。
- 玩法表仅为人工分组，四列按服务端、客户端、玩家、居民分开记录。只有分项实测能推进验收。总目标仍需补齐全部版本的归类、可达性、费用、状态变化、重登及实际自然运行。P1 从出生村练级、补给与恢复开始。

pins.json 固定封存清单摘要。seal.py 在采集、验证前后按 Git 对象复核 server、client 和 proto，并封存参考数据、基础包、工具和各组输出指纹。不能跨批沿用 TSV、JSON 或测试日志。更新基线时重新建立 pins.json 并人工核对授权的源包。特训表按全局、渔村和特殊楼层分别统计，条数包含跨区重复模板，不等于可学习宠物数。原稿联系通过导入工具对相对路径的 SHA256 前 12 位匹配脚本及分段，命中只证明编号关联。
