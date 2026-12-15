package world

// A target belongs to one verified top-level route and its exact endpoint.
// Two routes can end at the same tile with different desired drops. Use
// battle.NewEnemy's template name for pets, never the enemy row label.
type arrivalTarget struct {
	floor, x, y      int
	item, secondItem int
	pet              string
}

// #763: Both interpreters reached each endpoint in isolated replay.
// TestArrivalTargetEncounters checks the destination against the encounter
// picker, including the server's restored capture areas and quest drops.
// These are objectives only. Actual rewards still come from native battles.
var arrivalTargets = map[string]arrivalTarget{
	"s2-71b59fd52761": {floor: 30508, x: 16, y: 7, item: 11879}, // 千年龟的壳
	"s2-d0b41a569350": {floor: 30508, x: 16, y: 7, item: 13081}, // 未知的壳
	// #836: exact endpoint and species matches, including routes starting mid-trip.
	"s2-068f1451313b-walk": {floor: 400, x: 39, y: 101, pet: "布拉奇多斯"},
	"s2-0e0c92a4879f-walk": {floor: 31204, x: 55, y: 45, pet: "格尔格"},
	"s2-1082f2b2bade-walk": {floor: 10601, x: 43, y: 18, pet: "卡达鲁卡斯"},
	"s2-1a7cd315f35f-walk": {floor: 8014, x: 7, y: 13, pet: "塔克"},
	"s2-1e99ac702156-walk": {floor: 817, x: 324, y: 28, pet: "罗多克雷"},
	"s2-1f00192e6442-walk": {floor: 10602, x: 40, y: 4, pet: "柯伊达"},
	"s2-2bc56c165e6b-walk": {floor: 817, x: 358, y: 167, pet: "斯达克"},
	"s2-2cbe4a03c967":      {floor: 200, x: 81, y: 1140, pet: "卡克尔"},
	"s2-34cd3dea13ed-walk": {floor: 31204, x: 30, y: 53, pet: "奇拉顿"},
	"s2-4125771eecf0-walk": {floor: 100, x: 599, y: 216, pet: "火鸡"},
	"s2-44321b14ab53-walk": {floor: 31904, x: 21, y: 15, pet: "玛恩摩"},
	"s2-4a18b386e71b-walk": {floor: 21013, x: 15, y: 10, pet: "利则诺顿"},
	"s2-53b729f82b9f-walk": {floor: 817, x: 334, y: 231, pet: "史卡鲁"},
	"s2-5669ce64c8c1":      {floor: 20405, x: 39, y: 15, pet: "可利多洛斯"},
	"s2-5ab88d46e3e6-walk": {floor: 817, x: 326, y: 26, pet: "西斯达"},
	"s2-5c0e90efdb9e-walk": {floor: 817, x: 363, y: 114, pet: "贝瑞里"},
	"s2-5d8c0e010b4f-walk": {floor: 817, x: 164, y: 84, pet: "史菲洛"},
	"s2-5d9ad6129c7c-walk": {floor: 7402, x: 20, y: 118, pet: "玛斯贝卡"},
	"s2-7ac44724cc88-walk": {floor: 817, x: 74, y: 366, pet: "多瑞里"},
	"s2-7c6e75007c1d-walk": {floor: 8009, x: 38, y: 23, pet: "多格斯"},
	"s2-80399b1cdaa6-walk": {floor: 8000, x: 44, y: 15, pet: "艾柏瑞"},
	"s2-9004295d01e1-walk": {floor: 817, x: 54, y: 161, pet: "史克杰"},
	"s2-950ca5655b1f-walk": {floor: 21013, x: 20, y: 28, pet: "洛奇安"},
	"s2-9b5a4051d7e2-walk": {floor: 31401, x: 46, y: 29, pet: "姆伊"},
	"s2-a1de9b30de00-walk": {floor: 31906, x: 25, y: 26, pet: "恩摩摩"},
	"s2-a9745c49ca22-walk": {floor: 8009, x: 17, y: 30, pet: "呼萨瑞"},
	"s2-b3526f70c4f9":      {floor: 11003, x: 35, y: 3, pet: "卡梅兰恩"},
	"s2-ce182191e057-walk": {floor: 100, x: 608, y: 206, pet: "奇宝"},
	"s2-e1909e854928-walk": {floor: 817, x: 151, y: 437, pet: "罗特克拉"},
	"s2-f32d8523e5de-walk": {floor: 100, x: 608, y: 208, pet: "布比"},
	"s2-fc6dacb1af8e-walk": {floor: 100, x: 443, y: 148, pet: "呼拔拔"},
	"s2-ff6d9ac31fad-walk": {floor: 8000, x: 29, y: 33, pet: "卡特"},

	"s2-032faac2d882": {floor: 10201, x: 20, y: 30, pet: "加克拉"},
	"s2-057cf5a733a1": {floor: 817, x: 155, y: 56, pet: "卡伯"},
	"s2-0a4f0100af8b": {floor: 100, x: 568, y: 403, pet: "绿龟"},
	"s2-0d7ac79d6dd0": {floor: 60341, x: 29, y: 14, pet: "杨格斯"},
	"s2-0f230f3c1a57": {floor: 11004, x: 31, y: 3, pet: "石龟"},
	"s2-0fd48390674b": {floor: 200, x: 147, y: 801, pet: "海主人"},
	"s2-12a6dc0b67c1": {floor: 20104, x: 22, y: 30, pet: "卡拉卡利"},
	"s2-253b90722c86": {floor: 701, x: 185, y: 139, pet: "裘里蛙"},
	"s2-3177100e54d7": {floor: 5540, x: 451, y: 507, pet: "布莱兹"},
	"s2-33d64ef9e996": {floor: 300, x: 104, y: 144, pet: "玛恩摩洛斯"},
	"s2-39355f7cadd8": {floor: 817, x: 101, y: 92, pet: "康尔特"},
	"s2-4303f05185b6": {floor: 817, x: 380, y: 209, pet: "特利斯克"},
	"s2-4a771660a81b": {floor: 7352, x: 85, y: 14, pet: "雷德力克斯"},
	"s2-4b2fa24236e4": {floor: 701, x: 300, y: 194, pet: "史凯鲁"},
	"s2-4daec0dfdee5": {floor: 60009, x: 34, y: 39, pet: "蓝龟"},
	"s2-4e9a8b133002": {floor: 200, x: 403, y: 187, pet: "布伊比"},
	"s2-55a311cf8048": {floor: 700, x: 80, y: 214, pet: "呼鲁鲁"},
	"s2-5d07bbef192c": {floor: 5540, x: 211, y: 368, pet: "伊夫霍恩"},
	"s2-5d31dfc059c3": {floor: 100, x: 545, y: 389, pet: "龟之盾"},
	"s2-5f3bf2539055": {floor: 817, x: 320, y: 95, pet: "那尔斯"},
	"s2-60d16e5157fc": {floor: 200, x: 275, y: 495, pet: "尼可斯"},
	"s2-62552fec1720": {floor: 200, x: 471, y: 636, pet: "贝鲁卡"},
	"s2-65f34775df5c": {floor: 300, x: 461, y: 523, pet: "拉奇鲁哥"},
	"s2-669eb80ac11d": {floor: 200, x: 624, y: 697, pet: "克克洛斯"},
	"s2-67a9294ba326": {floor: 817, x: 60, y: 161, pet: "特雷沙"},
	"s2-6be21021b168": {floor: 817, x: 237, y: 50, pet: "伯洛西"},
	"s2-6ef1fa4f2f68": {floor: 7352, x: 12, y: 24, pet: "司尔顿"},
	"s2-7d296d21d6c8": {floor: 300, x: 441, y: 104, pet: "邦奇诺"},
	"s2-81470a8fa912": {floor: 5507, x: 46, y: 24, pet: "布洛多斯"},
	"s2-82301e49480b": {floor: 300, x: 136, y: 42, pet: "玛摩那斯"},
	"s2-8742655cf23e": {floor: 700, x: 130, y: 70, pet: "塔斯夫"},
	"s2-89b7cf78c424": {floor: 60300, x: 7, y: 18, pet: "贝洛金"},
	"s2-9185386df831": {floor: 20102, x: 23, y: 8, pet: "鲍"},
	"s2-96c04912bccb": {floor: 817, x: 73, y: 132, pet: "布斯迪"},
	"s2-9b2be772740c": {floor: 300, x: 170, y: 350, pet: "格尔顿"},
	"s2-9b4e8da7cfc3": {floor: 817, x: 314, y: 136, pet: "伊克多"},
	"s2-b484c4c7bdcc": {floor: 300, x: 225, y: 350, pet: "格鲁西斯"},
	"s2-bbc8ac67fc62": {floor: 500, x: 500, y: 517, pet: "邦恩多斯"},
	"s2-c2071a5eab8e": {floor: 707, x: 340, y: 132, pet: "乌宝依"},
	"s2-c5ae56832c4f": {floor: 20507, x: 42, y: 22, pet: "贝洛宝克尔"},
	"s2-c7b9488d538b": {floor: 60301, x: 70, y: 15, pet: "砂鲨"},
	"s2-c7cdea3a304f": {floor: 20301, x: 195, y: 127, pet: "加比"},
	"s2-d859310bb06e": {floor: 703, x: 45, y: 98, pet: "威比"},
	"s2-e13ec0a45748": {floor: 60300, x: 49, y: 22, pet: "龟之钢"},
	"s2-e2ef50cc8694": {floor: 200, x: 231, y: 563, pet: "克邦凯斯"},
	"s2-f1c3ac660d1d": {floor: 60065, x: 71, y: 11, pet: "克洛恩"},
	"s2-f6ccf26ab404": {floor: 10101, x: 12, y: 40, pet: "贝洛洛克"},
	"s2-f700ddf655ad": {floor: 300, x: 526, y: 101, pet: "扬奇洛斯"},
	"s2-f75ed33d17dc": {floor: 8003, x: 12, y: 43, pet: "洛安奇"},
	"s2-016f789ce54f": {floor: 10001, x: 34, y: 25, item: 1572},                   // 麻黄芽
	"s2-021e3f73de74": {floor: 817, x: 376, y: 199, item: 1729, secondItem: 1744}, // 红色珊瑚碎片2、火山岩碎片2
	"s2-088f953d8866": {floor: 300, x: 215, y: 371, item: 11848},                  // 点不燃的皮
	"s2-1407b3e16c6e": {floor: 300, x: 155, y: 229, item: 1575},                   // 金线藻
	"s2-196dec602824": {floor: 30305, x: 55, y: 52, item: 11828},                  // 骨的化石
	"s2-1bf79aa32bb2": {floor: 20801, x: 34, y: 61, item: 1571},                   // 麻黄藻
	"s2-1deb747ac61e": {floor: 706, x: 165, y: 131, item: 20237},                  // 红宝石矿
	"s2-392e810fe6d3": {floor: 5507, x: 17, y: 65, item: 13083},                   // 不知名的花
	"s2-5d9535150707": {floor: 5501, x: 11, y: 54, item: 1581},                    // 新月蕨
	"s2-5efe16b1a642": {floor: 705, x: 23, y: 208, item: 20235},                   // 铜矿
	"s2-6c6baa6b0d84": {floor: 60005, x: 34, y: 22, item: 20234},                  // 铁矿
	"s2-7ce4c8342dda": {floor: 500, x: 213, y: 347, item: 1578},                   // 新月果
	"s2-889c46ac59e6": {floor: 30701, x: 13, y: 16, item: 1576},                   // 金线芽
	"s2-8c26870c524e": {floor: 60341, x: 23, y: 5, item: 13082},                   // 最坚实的绳
	"s2-a242bb33ab36": {floor: 300, x: 155, y: 229, item: 11899},                  // 千年花
	"s2-a9be48e5c725": {floor: 30701, x: 14, y: 12, item: 12009},                  // 最上级的水晶
	"s2-ad72914c2782": {floor: 817, x: 279, y: 110, item: 1728, secondItem: 1743}, // 红色珊瑚碎片1、火山岩碎片1
	"s2-b896a9db9acc": {floor: 11001, x: 4, y: 37, item: 1568},                    // 水青芽
	"s2-b94f1adcbd62": {floor: 20101, x: 24, y: 61, item: 1569},                   // 水青蕨
	"s2-ba5c0d0b4863": {floor: 10601, x: 30, y: 44, item: 1567},                   // 水青藻
	"s2-c1878dd27015": {floor: 20301, x: 274, y: 129, item: 1573},                 // 麻黄蕨
	"s2-cdc77d9a463b": {floor: 5502, x: 25, y: 52, item: 13077},                   // 光之牙
	"s2-ddf38c8b1066": {floor: 704, x: 89, y: 93, item: 13086},                    // 梦之树的叶
	"s2-dfe679290196": {floor: 31301, x: 11, y: 16, item: 20241},                  // 珍珠
	"s2-e825b3f3fd28": {floor: 11207, x: 8, y: 44, item: 11878},                   // 年代久远的壳
	"s2-fb832a26f48a": {floor: 30305, x: 44, y: 36, item: 11829},                  // 龙骨的化石
	"s2-fc4d80605f53": {floor: 703, x: 14, y: 212, item: 20238},                   // 蓝宝石矿
}
