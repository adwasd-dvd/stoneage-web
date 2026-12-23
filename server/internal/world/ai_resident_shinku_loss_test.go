package world

import (
    "testing"
    "time"

    "sa/server/internal/activities"
    "sa/server/internal/data"
)

func TestResidentShinkuNoProgress(t *testing.T) {
    w, _, game := setup(t)
    checked := false
    w.Do(func(){
        e, now := setupShinkuPacking(t, w, game)
        w.Rules.EncounterRate = 0
        plan := activityPlanByID(t, "shinku-cave")
        program := &activities.Script{ID:"test-shinku",Title:plan.Title,Code:[][]string{{"activity",plan.ID}}}
        w.aiActors.activityScripts = map[string]*activities.Script{plan.ID:program}
        w.aiActors.scripts = map[string]*activities.Script{program.ID:program}
        r:=e.aiActor.resident
        bid := residentBid{Goal:"quest",Quest:plan.ID,Script:program.ID}
        r.intent=residentIntent{Goal:"quest", Ranking:&[13]residentBid{bid}, Until:now.Add(time.Minute)}
        onward:=e.inv[data.EquipSlots]
        q,ok:=w.residentQuestTravelQuote(e,plan)
        if !ok || q.cost!=7500 || q.offer.shop==nil || !scriptItemMatches(q.offer.good.def,q.offer.good.def.Name,"feather:3300") { t.Error("missing outbound quote");return }
        c:=residentCounter(q.offer.shop)
        w.placeOnFloor(e,fishingVillage,c.x,c.y,0)
        start,gold:=*now,e.char.Gold
        for range 3 {
            e.stepTokens=StepBurst
            w.runResidentScoredAction(e,bid)
            if r.script!=nil { break }
        }
        if r.script==nil || r.script.activityID!=plan.ID || gold-e.char.Gold!=7500 || e.floor!=3300 || w.residentQuestFeatherCount(e,"feather:3300")!=0 || e.inv[data.EquipSlots]!=onward {
            t.Errorf("expected one paid 3300 flight, floor=%d paid=%d running=%v goal=%s",e.floor,gold-e.char.Gold,r.script!=nil,e.aiActor.goal);return
        }
        *now=now.Add(3*time.Second)
        w.chargeResidentBattleLoss(e,residentTrainingScore{Deaths:1,Defeats:1})
        w.stepResidentScript(e)
        outcome:=r.scriptExperience[program.ID]
        if !r.returning || outcome.Deaths!=1 || outcome.XP!=0 || outcome.QuestChanged || r.script!=nil { t.Errorf("unexpected outcome %+v",outcome);return }
        w.placeOnFloor(e,fishingVillage,c.x,c.y,0)
        r.returning=false
        *now=start.Add(1580*time.Second)
        e.char.Level++
        e.char.HP,e.char.MP=w.maxHPMP(e)
        if w.residentActivityCoolingAfterDeath(e,program) { t.Error("normal cooldown still active");return }
        before:=e.char.Gold
        q,ok=w.residentQuestTravelQuote(e,plan)
        e.stepTokens=StepBurst
        w.runResidentScoredAction(e,bid)
        if ok || q.goldGap!=nil || e.char.Gold!=before || e.inv[data.EquipSlots]!=onward || w.residentQuestFeatherCount(e,"feather:3300")!=0 {
            t.Errorf("same outbound risk after 1580s, quote=%d paid=%d",q.cost,before-e.char.Gold)
        }
        checked=true
    })
    if !checked || w.Panics()!=0 {t.Fatal("incomplete retry check")}
}
