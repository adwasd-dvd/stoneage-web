# 8801 游戏知识库公开目录

在客户端打开「辅助」的脚本页，展开「游戏知识库」。输入地图编号、宠物名、NPC 名或物品编号。用空格组合关键词，用 `#2561` 精确匹配物品编号。南岛同一任务石有两条路线，可再输入「B线」。只有当前角色脚本列表里有对应入口时，才会显示「查看对应脚本」。点击仅选中脚本，仍要核对角色条件、价格和确认提示。

输入「乌力乌力成长」或「乌力乌力和乌力斯坦成长」查询或并排核对两条资料。也可在附近频道询问居民。双宠查询需用两个已收录的完整宠名。

图鉴与旧攻略用字有差异时，可用任一名称搜索。例如「霍尔克和缪娜成长」。HTTP 目录和 `--catalog growth` 顶层的可选数组 `growthAliases` 用 `pet` 对应原记录，`albumName` 为图鉴名称，`albumNumber` 为游戏显示的编号（从 1 开始）。旧版无此字段时按原名检索。同一行只计一次。相簿编号不能用作宠物模板编号或交付依据。

## 外部工具

向游戏网页所在的服务请求 `GET /guide/v1/catalog.json`。支持 HEAD，可独立读取，无需登录。使用固定路径，不附带账号、关键词、存档或会话凭据。服务未开放跨域浏览器读取。响应为 UTF-8 JSON，顶层 `schema` 为 `stoneage.guide.v1`。非成功响应、未知版本或资料缺失时停止使用，保留普通脚本入口。客户端只在首次展开时加载，服务更新后请刷新页面。

|字段|对应的 stoneage-guide --catalog 参数|说明|
|---|---|---|
|darkCave|dark-cave|漆黑洞窟十层、二十层固定首领战。layer 是楼层，floor 与 x、y 是 NPC 出生中心。enemies 按原版配置顺序给出敌人编号和等级。landingFloor、landingX、landingY 是战胜落点。旧版目录可缺省。|
|travel|travel|单人羽毛的物品编号、柜台位置、参考单价与落点|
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
