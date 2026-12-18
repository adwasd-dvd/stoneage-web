package world

import "sa/server/internal/activities"

const saltPlan = "salt-merchant"

var residentSaltScript = activities.Script{
	ID: "native-salt-merchant", Title: "盐矿 · 从地城到盐商比兹", Category: "任务",
	Purpose: "91 级起，完成金飞航空后从地城传送师出发。单人找沙尔特接取，步行去伊甸找比兹。完成后停下，回去找沙尔特可另接寻药。保留哈罗的香草。",
	Code:    [][]string{{"activity", saltPlan}},
}
