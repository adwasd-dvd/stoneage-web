import unittest
from receipt_plan import plan
from queue_replay import replay

class Test(unittest.TestCase):
    def test_delivery(self):
        a = dict(sender="DEV-01",receiver="PM",issue="2799",request="r1",
                 card="RAK-20",head="e"*40,stage="precheck",kind="complete",
                 evidence="123",part="one")
        b = dict(a,part="two",evidence="124")
        self.assertEqual(plan([a,b]),[dict(action="ONE_RESULT",indices=[0,1])])
        for key,value in dict(sender="DEV-02",receiver="QA",issue="53",card="RAK-18",
                              request="r2",stage="review",head="b"*40).items():
            self.assertEqual(len(plan([a,dict(b,**{key:value})])),2)
        for kind in ("file","failure","question","approval","handoff","release","unknown"):
            self.assertEqual(plan([a,dict(b,kind=kind)])[1]["action"],"SEPARATE_NOW")
        for bad in (dict(b,part="one"),a,dict(b,head=""),dict(b,secret="x")):
            with self.assertRaises(ValueError):
                plan([a,bad])
        self.assertEqual([len(g["indices"]) for g in plan([dict(a,part=str(i)) for i in range(9)])],[4,4,1])

    def test_replay(self):
        def job(i, **kw):
            return dict(dict(arrival=i,started=i,ended=i+10,trigger="bot_message",
                             linked=True,parent=1,detached=False),**kw)
        rows=[job(0),job(1),job(2),job(3,parent=2)]
        fifo=list(replay(rows))
        self.assertEqual([s for x,s,t,j in fifo],[0,10,20,30])
        batch=list(replay(rows,"batch"))
        self.assertEqual([(s,t) for x,s,t,j in batch],[(s,t) for x,s,t,j in fifo])
        self.assertEqual([j for x,s,t,j in batch],[0,0,1,0])
        other=[job(0,trigger="user"),job(2,trigger="tickets"),job(4)]
        self.assertEqual(list(replay(other))[0][1],12)
        self.assertEqual(list(replay(other,"serial"))[-1][1],20)

    def test_gate(self):
        from queue_replay import gate
        old = {("PM",d,"bot_message"):[({"arrival":0},10,11,0)] for d in (0,1)}
        new = {k:[({"arrival":0},9,10,0)] for k in old}
        self.assertTrue(gate(old, old))
        self.assertTrue(gate(old, {}))
        self.assertFalse(gate(old,new))
        old["QA",1,"tickets"] = [({"arrival":0},0,5,0)]
        new["QA",1,"tickets"] = [({"arrival":0},2,7,0)]
        self.assertTrue(gate(old,new))
