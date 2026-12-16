"""Independent offline cross-check of the pinned report and exported sheets."""
import base64
import csv
import gzip
import io
import json
import re
import sys
import zipfile
from collections import Counter
from pathlib import Path

out = Path(sys.argv[1])
html = (out/'8801-P0.html').read_text()
data = re.search(r"atob\('([A-Za-z0-9+/=]+)'\)", html)[1]
meta, tables = json.loads(gzip.decompress(base64.b64decode(data)))
assert meta['commit'] == Path(__file__).with_name('baseline').read_text().strip()
with zipfile.ZipFile(out/'8801-P0.zip') as z:
    assert z.testzip() is None
    assert json.loads(z.read('baseline.json')) == meta
    for key, rows in tables.items():
        with io.TextIOWrapper(z.open(key+'.csv'),encoding='utf-8-sig',newline='') as f:
            assert len(list(csv.reader(f))) == len(rows)+1, key
    totals = Counter(r[0] for r in list(csv.reader(io.StringIO(z.read('manifest.csv').decode('utf-8-sig'))))[1:])
    assert totals == {r[2]: int(r[3].split()[0]) for r in tables['范围']}
assert all(len(r[3].split('｜')) == 4 for r in tables['玩法'])
assert len(set(r[2].split()[0] for r in tables['道具'])) == len(tables['道具']) == 17238
assert sum(r[1]!='仅重建表' for r in tables['道具']) == 14101
assert sum(r[1]!='仅参考表' for r in tables['道具']) == 17039
assert len(tables['脚本']) == 998
assert sum(r[1]=='仅带路' and r[3].startswith('版本任务') for r in tables['脚本']) == 239
assert len(tables['明确差异']) == 22
assert len(tables['技能书']) == 53
assert len(tables['复测']) == 40
assert len(tables['NPC']) == 3125
assert Counter(r[2].split()[-1] for r in tables['特训物种表']) == {'渔村':124,'楼层7405':8}
assert Counter(r[1] for r in tables['原稿关联']) == {'同源编号':128,'待查替代':30}
print(len(tables), 'sheets,', sum(totals.values()), 'files')
