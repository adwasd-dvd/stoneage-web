# 8801 游戏知识库公开目录

在客户端打开「辅助」的脚本页，展开「游戏知识库」。输入地图编号、宠物名、NPC 名或物品编号。用空格组合关键词，用 `#2561` 精确匹配物品编号。南岛同一任务石有两条路线，可再输入「B线」。只有当前角色脚本列表里有对应入口时，才会显示「查看对应脚本」。点击仅选中脚本，仍要核对角色条件、价格和确认提示。

输入「乌力乌力成长」或「乌力乌力和乌力斯坦成长」查询或并排核对两条资料。也可在附近频道询问居民。双宠查询需用两个已收录的完整宠名。

图鉴与旧攻略用字有差异时，可用任一名称搜索。例如「霍尔克和缪娜成长」。HTTP 目录和 `--catalog growth` 顶层的可选数组 `growthAliases` 用 `pet` 对应原记录，`albumName` 为图鉴名称，`albumNumber` 为游戏显示的编号（从 1 开始）。旧版无此字段时按原名检索。同一行只计一次。相簿编号不能用作宠物模板编号或交付依据。

## 玛蕾菲雅看风景

一代 MM 在卡坦从 15 解限到 20 后，可按条目中的可选字段 `practice` 规划返程。`soloItem` 对应 `travel[].itemId`，可查单人羽毛的落点和参考柜台。`practice.floor`、`x`、`y` 是野外练宠地，羽毛只能送到村里。旧目录或其他阶段可缺少此字段。先核对任务、项链和宠物主人。组队、带货或持有 2609、2704 时不要用单人羽毛。步行过愿藏桥需要检查太阳神首饰和战力。不要根据公开资料自动消耗物品。

一代 MM 的 30 级和 35 级条目也提供 `practice`。解限后用 `soloItem` 13061 到萨村，再走到柯尔克坑道三层 10103（43,43）。练至本次上限后，换回主战宠，检查人宠体力和补给。`returnSoloItem` 13063 表示可用背包内的单人羽毛到加加村，随后步行到近藏桥。此字段可缺省，不能据此推断有货、价格或已过桥。

一代 MM 的 40 级条目在解限后指向福尔德村。可用单人羽毛 13065，从村内步行至 30104（20,40）附近练到 45 级。检查补给、战力、成人礼和人物 65 级条件，再换主战宠，用单人羽毛 13066 前往奇喀喀村，接碧青洞窟路线。组队、带货或携有 2609、2704 时勿飞。

一代 MM 的 45 和 50 级条目沿用福村练宠点。解限后 `soloItem` 13065 去福村，再步行至 30104（20,40）。达到 50/50 时，`returnSoloItem` 13063 去加加村，步行到森林洞窟 20105（25,36）。达到 55/55 时，`returnSoloItem` 13065 回福村，再步行到奇努伊 6000（32,76），无需登机。两个字段同为 13065 时，往返各用一枚。工具应按宠物当前等级与上限判断下一步，不能把同编号的两次行程合并为一次消耗。

版本看板归在 P2（2.5）。搜索「一代 MM 15级」「二代MM25」「玛蕾菲雅65级」或到附近频道询问「二代 MM 25 级去哪看风景？」。查询以当前等级为准。宠物必须达到这一级上限，先由主人放到面前，对话后收回并核对新的上限。只听到伤势提示时先恢复。65 级需留三个道具空位。二代 25 级有两处可选，在 5578 可能要再次对话。

命令行可设置 `STONEAGE_GUIDE_DATA` 指向本服游戏数据目录，然后执行 `stoneage-guide --answer '二代 MM 25 级去哪看风景？'`。居民模型和工具共用现场问答的景点规则。未加载资料、代际冲突或没有该等级记录时，不用旧攻略猜地点。

公开目录提供景点资料。当前角色能否出发、路线、任务状态、战宠和补给要在游戏内另行确认。到站不会自动给玩家提升上限。79 级转宠另有条件。

## 外部工具

向游戏网页所在的服务请求 `GET /guide/v1/catalog.json`。支持 HEAD，可独立读取，无需登录。使用固定路径，不附带账号、关键词、存档或会话凭据。服务未开放跨域浏览器读取。响应为 UTF-8 JSON，顶层 `schema` 为 `stoneage.guide.v1`。非成功响应、未知版本或资料缺失时停止使用，保留普通脚本入口。客户端只在首次展开时加载，服务更新后请刷新页面。

|字段|对应的 stoneage-guide --catalog 参数|说明|
|---|---|---|
|marefia|marefia <游戏数据目录>|按 generation（1、2）和 level（实际等级与当前上限）筛选全部匹配项。floor 为地图，nextLimit 为对话成功后的上限，freeBag 为建议预留道具格数，action 为主人操作说明。此数组可缺省。|
|darkCave|dark-cave|漆黑洞窟十层、二十层固定首领战。layer 是楼层，floor 与 x、y 是 NPC 出生中心。enemies 按原版配置顺序给出敌人编号和等级。landingFloor、landingX、landingY 是战胜落点。旧版目录可缺省。|
|travel|travel|单人和集体羽毛的物品编号、柜台位置、参考单价与落点。搜「福尔德羽毛」比较渔村集体票与村内单人票，使用前按脚本核对队伍和费用|
|storage|storage|普通寄放和账号仓库的容量、计费依据与限制。counterOrDefault 的 baseGold 是缺省费用|
|materials|materials|材料、柜台和加工示例。加工有消耗，结果不保证|
|brothers|brothers|智慧晶石五选一，成长数值仅供参考|
|growth|growth|按宠名索引的成长参考，四项为 referenceHpGrowth、referenceAttackGrowth、referenceDefenseGrowth、referenceSpeedGrowth。与居民选宠使用同一份资料，不推断模板、捕获地点或个体结果。旧版可缺省|
|katan|katan|卡坦事件 35 的普通鱼。stage 为交付批次，同批两只都要恰好 25 级。第二批需背包有凭证 2607。较早的 v1 服务可能没有此字段|
|jot|jot|南岛 A、B 线。按 requiredStone 与 flowerDone 联合筛选。fullRouteReturnBefore 描述全程辅助路线|
|sot|sot|萨岛 C、D 线。完成三龙走 C，未完成走 D|

每个字段为对应命令导出的 records 数组。两岛报名步序为 0，领奖为 13。地图字段 floor 和坐标 x、y 表示目标位置。公开资料不包含角色实况、现价或操作许可。

以下 Python 函数接收游戏服务根地址和任务石编号，返回所有匹配的南岛站点。调用者可用自己的授权状态另行筛选。

```python
import json
from urllib.request import urlopen

def south_stops(origin, stone):
    with urlopen(origin.rstrip("/") + "/guide/v1/catalog.json", timeout=8) as response:
        guide = json.load(response)
    if guide.get("schema") != "stoneage.guide.v1":
        raise ValueError("不支持的知识库版本")
    return [(r["line"], r["floor"], r["x"], r["y"])
            for r in guide["jot"] if r.get("requiredStone") == stone]
```


离线查询使用本服游戏数据目录，命令 `stoneage-guide --catalog marefia ./gamedata` 读取其中的 `npc/pettalk` 文件，输出 `stoneage.marefia.v1`。HTTP 目录使用开服时加载的同一份规则。标准数据有一代 14 条、二代 15 条，79 级无升限记录。以下 Python 代码对已读入的 HTTP 目录 `doc` 保留同级的所有候选。

```python
if doc.get("schema") != "stoneage.guide.v1":
    raise ValueError("目录版本不匹配")
options = [row for row in doc.get("marefia", [])
           if row["generation"] == 2 and row["level"] == 25]
for row in options:
    print(row["floor"], row["nextLimit"], row["action"])
```

### 素材在哪里打

在客户端或居民问答里可以问「千年花在哪里打」。命令行用 `stoneage-guide --answer '哪里打麻黄藻'`。将 `STONEAGE_GUIDE_DATA` 指向游戏数据目录。如果服务器启用了渔村参考包，将 `STONEAGE_GUIDE_REFERENCE` 指向同一份参考包，以便查到补回的任务掉落。

回答列出默认任务状态下遇敌抽样核实的地点和怪物。特定事件、携带品或服务器掉落设置可能改变结果。未命中只表示当前资料没有确认来源。台账另外提供居民自己的寄存数量、近期重复获取记录和已派采集路线，这些信息不会出现在公共回答里。

### MM 灵石与镶嵌

在游戏知识库搜「MM满石」「火灵石哪里打」或「#19627」。公开目录的 `stones` 列出四处猎场及纯项链对应的成长项，`socketAdvice` 说明任务项链、祖母交换顺序和随机结果。工具可用 `stoneage-guide --catalog stones` 读取同一份公开资料。旧版打石路线只走到入口。若当前服脚本目录提供对应的 `script`，可从知识库查看从村子经守人到洞内遇敌点的路线。人物需完成成人礼、达到守人等级、单人携带 #19624 并留两个空格。到站后玩家自行遇敌、战斗和返程。15% 是对应人龙的基础携石率，每次遇敌还要先抽到对应敌群。

本人在 65 至 73 级打开「MM · 按进度继续」，可核对背包中的灵项链对这只宠物的实际净增量。玩家自行确认使用。居民会保留最后一颗灵石，并拒绝任何会让某一项成长下降的结果。满石指体、攻、防、敏成长各 50。74 级起仍会消耗项链，但不会提升成长。
