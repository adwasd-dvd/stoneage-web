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
        for bad in (dict(b,part="one"),a,dict(b,evidence="123"),dict(b,evidence=__import__("hashlib").sha256(b"").hexdigest()),dict(b,head=""),dict(b,secret="x")):
            with self.assertRaises(ValueError):
                plan([a,bad])
        self.assertEqual([len(g["indices"]) for g in plan([dict(a,part=str(i),evidence=str(i)) for i in range(9)])],[4,4,1])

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

    def test_query_path(self):
        from pathlib import Path
        here = Path(__file__).resolve().parent
        rel = "../../scripts/rakazo/queue_sample.sql"
        self.assertIn("-f " + rel, (here / "README.md").read_text())
        self.assertIn("BEGIN READ ONLY;", (here / rel).read_text())
        self.assertFalse((here / "queue_sample.sql").exists())

    def test_interruption(self):
        rows = [dict(arrival=i,started=i,ended=i+10,trigger="bot_message",
                     linked=True,parent=1,detached=False) for i in range(3)]
        rows.append(dict(rows[0],trigger="user",arrival=12,started=12,ended=100))
        for mode in ("batch","fifo"):
            self.assertEqual([s for _,s,_,_ in replay(rows,mode)], [0,10,100])

    def test_run(self):
        import contextlib, io, json
        from queue_replay import run, DAY
        def row(kind,a,s,e,status="completed"):
            return dict(seat="PM",channel=1,trigger=kind,arrival=a,started=s,
                        ended=e,status=status,linked=False,detached=False)
        rows = [row("bot_message",-10,-10,-1),row("tickets",1,1,3,"failed")]
        for d in (0,DAY):
            rows += [row("tickets",d+1000,d+1500,d+1600),
                     row("bot_message",d+1550,d+1600,d+1700),
                     row("user",d+2000,d+2000,d+2030)]
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            data=run(map(json.dumps,rows))
        for (mode,_), records in data.items():
            self.assertEqual(len(records),6)
            for key,group in records.items():
                self.assertEqual(len(group),1)
                if key[2]=="tickets":
                    self.assertEqual(group[0][1]%DAY,1000 if mode=="serial" else 1500)
        self.assertIn("incomparable",out.getvalue())
        self.assertIn("incomplete records",out.getvalue())
