"""Read-only indices for a staged 8801 build. No player database or network."""
import argparse
import seal
import base64
import csv
import gzip
import hashlib
import io
import json
import re
import zipfile
from collections import Counter, defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent
UNKNOWN = '跨版待定'
STAGES = {'1.82':'P1','2.0':'P2','2.5':'P2','3.0':'P3','4.0':'P3',
          '5.0':'P4','6.0':'P4','7.0':'P5','7.5':'P5','8.0':'P6','8.5':'P6'}


def sha(b):
    return hashlib.sha256(b).hexdigest()


def decode(b):
    try:
        return b.decode('utf-8-sig')
    except UnicodeDecodeError:
        return b.decode('gb18030','replace')


def read_tsv(path):
    with path.open(encoding='utf8', newline='') as src:
        return list(csv.reader(src,delimiter='\t'))[1:]


def parse_version(folder):
    match = re.match(r'^(?:版本任务 › |石器时代1\.82→7\.5任务 › )(\d+\.\d+)',folder)
    if match and match[1] in STAGES:
        return match[1]
    return '8.0' if folder.startswith('8.0无毛交通') else UNKNOWN


def check_release(q):
    pkg = q/'pkg'
    owner = dict(line.split() for line in (pkg/'OWNER').read_text().splitlines()
                 if len(line.split()) == 2)
    for k,f in [('binary','saserver-ai'),('library','scripts.json'),('h5','H5-SERVED.SHA256SUMS')]:
        if sha((pkg/f).read_bytes()) != owner[k]:
            raise ValueError(f)
    for name in ('GAMEDATA','H5-SERVED'):
        for line in (pkg/(name+'.SHA256SUMS')).read_text().splitlines():
            digest,rel = line.split(None,1)
            file = pkg/rel if name=='GAMEDATA' else q/'candidate-h5'/(Path(rel).name or 'index.html')
            if sha(file.read_bytes()) != digest:
                raise ValueError(rel)
    return owner


def sweep(roots, rows, manifest):
    """Index declarative source evidence. Never claim a conditional is enabled."""
    trees = []
    macros = defaultdict(dict)
    proto = defaultdict(dict)
    funcs = defaultdict(list)
    maps = []
    images = set()
    for label,root in roots.items():
        if not root.is_dir():
            raise FileNotFoundError(label)
        digest = hashlib.sha256()
        size = 0
        count = 0
        for f in sorted(root.rglob('*')):
            if not f.is_file() or f.is_symlink() or '.git' in f.parts:
                continue
            rel = f.relative_to(root).as_posix()
            b = f.read_bytes()
            h = sha(b)
            digest.update(f'{h}  {rel}\n'.encode())
            size += len(b)
            count += 1
            manifest.append((label,rel,len(b),h))
            if label=='参考表' and rel.startswith('map/') and b.startswith(b'LS2MAP') and len(b)>=44:
                maps.append((str(int.from_bytes(b[6:8],'big')),decode(b[8:40].split(b'\0')[0]).split('|')[0],rel))
            if label=='素材' and rel.startswith('anim/') and f.suffix=='.json':
                images.add(f.stem)
            if label=='原稿二' and '【石器时代1.82→7.5任务】/' in rel:
                v = re.search(r'任务】/【([0-9.]+)',rel)
                rows['原稿'].append([v[1] if v else UNKNOWN,'目录归组',f.name,rel,h[:12]])
            if f.suffix.lower() not in {'.c','.cpp','.h','.hpp','.lua','.go','.js','.ts'}:
                continue
            src = decode(b)
            if f.name=='version.h' and rel in ('include/version.h','systeminc/version.h'):
                for n,line in enumerate(src.splitlines(),1):
                    m = re.match(r'\s*(//\s*)?#\s*define\s+(\w+)',line)
                    if m:
                        macros[m[2]].setdefault(label,[]).append(('注释' if m[1] else '定义')+str(n))
            if f.name in ('lssproto_serv.h','lssproto_cli.h'):
                for key,op in re.findall(r'\blssproto_(\w+?)_(send|recv)\s*\(',src):
                    proto[key].setdefault(label,set()).add(op)
            if f.name=='function.c' and label in ('GMSV','备份C'):
                for n,line in enumerate(src.splitlines(),1):
                    m = re.search(r'\{\s*\{\s*"(\w+)"\s*\}\s*,\s*(\w+)',line)
                    if m:
                        funcs[m[1]].append(f'{label} L{n} {m[2]}')
            if label=='Go':
                test = rel.endswith('_test.go')
                ai = f.name.startswith(('ai_', 'resident_')) or '_resident' in f.name
                topic = ('居民' if ai else 'Go')+('测试' if test else '函数')
                for m in re.finditer(r'(?m)^func\s+(?:\([^)]*\)\s*)?(\w+)\s*\(',src):
                    if test and not m[1].startswith(('Test','Fuzz','Example')):
                        continue
                    rows[topic].append([UNKNOWN,'静态定位',m[1],rel,'L'+str(src.count('\n',0,m.start())+1)])
            if label in ('客户端原版','GMSV','服务Lua','客户端Lua','下发H5','H5源码','备份C'):
                pat = r'(?m)^\s*(?:(?:local |async |export )*function\s+|(?:[\w:*]+[ \t]+)+\**)([\w.:]+)\s*\([^;{}]*?\)\s*\{' if f.suffix.lower()!='.lua' else r'(?m)^\s*(?:local\s+)?function\s+([\w.:]+)\s*\('
                for m in re.finditer(pat,src):
                    rows['源码符号'].append([UNKNOWN,label,m[1],rel,'候选 L'+str(src.count('\n',0,m.start())+1)])
        trees.append([UNKNOWN,'文件树',label,str(count)+' 文件 · '+str(size)+' 字节',digest.hexdigest()])
    rows['范围']=trees
    for title,index in [('版本宏',macros),('原协议',proto)]:
        for key,d in sorted(index.items()):
            rows[title].append([UNKNOWN,'双端线索' if 'GMSV' in d and '客户端原版' in d else '单端线索',key,
                                 ' / '.join(k+' '+','.join(sorted(v)) for k,v in d.items()),'仅文本匹配，包含条件分支'])
    for key,values in sorted(funcs.items()):
        rows['注册表'].append([UNKNOWN,'注册候选',key,' / '.join(values),'function.c'])
    return maps,images


def record_diff(rows, ref, live, images, maps):
    a = defaultdict(lambda:defaultdict(list))
    b = defaultdict(lambda:defaultdict(list))
    for kind,key,name,detail in live:
        if kind in ('NPC','传送点','骑乘按钮候选','特训楼层','特训物种表'):
            rows[kind].append([UNKNOWN,'加载重建',key+' '+name,detail,'runtimeGame'])
        else:
            b[kind][key].append((name,detail))
        if kind in ('骑乘按钮候选','宠物及敌人模板'):
            sprite = key if kind=='骑乘按钮候选' else detail
            rows['动画索引'].append([UNKNOWN,'存在同号文件' if sprite in images else '未见同号文件',
                                 key+' '+name,kind,'anim/'+sprite+'.json'])
    for key,name,path in maps:
        a['地图'][key].append((name,''))
    for kind,file,col,field in [('宠技','petskill2',6,2),('魔法','magic',4,2),('职业技能','profession',4,2),
                               ('敌人','enemy1',3,4),('敌群','group1',1,None),('宠物及敌人模板','enemybase1',6,36),
                               ('任务日志','jobdaily',0,3)]:
        for n,line in enumerate((ref/(file+'.txt')).read_bytes().split(b'\n'),1):
            line = line.strip()
            if not line or line.startswith((b'#',b'//')):
                continue
            parts = [x.strip() for x in decode(line).split('|' if kind=='任务日志' else ',')]
            try:
                key = str(int(parts[col]))
                a[kind][key].append((parts[2 if kind=='任务日志' else 0],parts[field] if field else ''))
            except (ValueError,IndexError):
                rows['读取例外'].append([UNKNOWN,'格式待查',file,'L'+str(n),'未计入编号'])
    def describe(seq):
        return ' / '.join(' '.join(x).strip() for x in sorted(seq)) or '—'
    for kind in sorted(set(a)|set(b)):
        for key in sorted(set(a[kind])|set(b[kind]),key=int):
            x,y=a[kind][key],b[kind][key]
            status='仅重建表' if not x else '仅参考表' if not y else '所选字段同' if sorted(x)==sorted(y) else '字段差异'
            rows[kind].append([UNKNOWN,status,key,describe(x),describe(y)])


def issues_and_scripts(rows, pkg, out):
    seen=set()
    for line in (out/'issues.jsonl').read_text().splitlines():
        n,state,title,date=json.loads(line)
        if n in seen:
            raise ValueError('重复工单 '+str(n))
        seen.add(n)
        rows['工单'].append([UNKNOWN,'开放' if state=='open' else '关闭','#'+str(n),title,date[:10]])
    programs=json.loads((pkg/'scripts.json').read_text())['programs']
    for v,_,title,rel,_ in rows['原稿']:
        key='s2-'+sha(rel.encode())[:12]
        linked=[p['id'] for p in programs if p['id']==key or p['id'].startswith(key+'-')]
        rows['原稿关联'].append([v,'同源编号' if linked else '待查替代',title,rel,' / '.join(linked) or key])
    for p in programs:
        folder=p.get('folder','')
        status='标明不可用' if p.get('unavailable') else '仅带路' if '仅带路' in p['purpose'] else '待核能力'
        rows['脚本'].append([parse_version(folder),status,p['title'],folder or p['category'],
                          (p.get('unavailable') or p['purpose'])+' · '+p['id']])


def build(root,q,out):
    seal.validate(root,q,out)
    owner=check_release(q)
    ref=root/'docs/ok-gmsv-data'
    orig=root/'original/reference-src/stoneage-master'
    src=q/'source'
    roots={'GMSV':root/'docs/gmsv-code','备份C':orig/'石器时代服务器端最新完整源代码/gmsv',
           '服务Lua':orig/'服务器端lua文件','客户端原版':orig/'石器时代8.5客户端最新源代码/石器源码',
           '客户端Lua':orig/'客户端lua文件','参考表':ref,'基础包':q/'pkg/gamedata',
           'Go':src/'server','H5源码':src/'client','下发H5':q/'candidate-h5',
           '素材':root/'original/saserver-v0.2.3-linux-amd64/assets','原稿一':root/'docs/脚本','原稿二':root/'docs/脚本2'}
    rows=defaultdict(list)
    manifest=[]
    maps,images=sweep(roots,rows,manifest)
    record_diff(rows,ref,json.loads((out/'runtime.json').read_text()),images,maps)
    issues_and_scripts(rows,q/'pkg',out)
    for p,types in json.loads((src/'proto/messages.json').read_text()).items():
        if p in ('c2s','s2c','types'):
            for name in types:
                rows['网页协议'].append([UNKNOWN,p,name,'messages.json','结构声明'])
    classes={'reference-only':'仅参考表','runtime-only':'仅重建表','same-entry':'所选字段同',
             'entry-difference':'入口差异','identity-difference':'名称图号或类型差异'}
    for r in read_tsv(out/'catalog.tsv'):
        rows['道具'].append([UNKNOWN,classes[r[1]],r[0]+' '+r[2],' '.join(r[3:8]),' '.join(r[8:])])
    for r in read_tsv(out/'manuals.tsv'):
        rows['技能书'].append(['6.0' if r[1]=='宠技罐头' else UNKNOWN,r[6],r[0]+' '+r[1],r[3]+' '+r[4],r[5]+' '+r[7]])
    for r in read_tsv(out/'exchanges.tsv'):
        rows['交换槽'].append([UNKNOWN,r[-1],f'地图 {r[0]} 坐标 {r[2]},{r[3]}',' '.join(r[6:10]),r[10]])
    for r in read_tsv(out/'dispatch.tsv'):
        rows['回调候选'].append([UNKNOWN,r[0],r[2]+' '+r[3],r[1],'需查专用入口或委托处理'])
    for r in read_tsv(out/'templates.csv'):
        rows['可获取模板'].append([UNKNOWN,r[8],r[0]+' '+r[1],r[3]+' '+r[4],r[5]+' '+r[7]])
    tests=(out/'p1.log').read_text()
    if re.search(r'--- (SKIP|FAIL)',tests) or len(re.findall(r'^ok\s+',tests,re.M))!=2:
        raise ValueError('incomplete isolated tests')
    for case in re.findall(r'^--- PASS: (\w+)',tests,re.M):
        rows['复测'].append([UNKNOWN,'隔离通过',case,'verify.sh','顶层用例，不含子用例'])
    for kind in ('技能书','回调候选','交换槽'):
        for v,cat,item,detail,more in rows[kind]:
            if cat in ('missing-skill','unregistered','empty-pool','missing-item','item-no-reference'):
                rows['明确差异'].append([v,cat,item,kind+' · '+detail,more])
    rows['玩法']=read_tsv(HERE/'cases.tsv')
    if owner['commit']!=(HERE/'baseline').read_text().strip():
        raise ValueError('revalidate cases.tsv against new build first')
    for k,v in rows.items():
        if not v or not all(len(r)==5 for r in v):
            raise ValueError(k)
        print(k,len(v),Counter(x[1] for x in v).most_common(6))
    meta={'commit':owner['commit'],'binary':owner['binary'],'library':owner['library'],'h5':owner['h5'],
          'issues':sha((out/'issues.jsonl').read_bytes()),'stages':STAGES}
    def csv_bytes(records):
        buf=io.StringIO()
        writer=csv.writer(buf)
        for record in records:
            writer.writerow(["'"+v if isinstance(v,str) and v.lstrip().startswith(('=','+','-','@')) else v for v in record])
        return buf.getvalue().encode('utf-8-sig')
    with zipfile.ZipFile(out/'8801-P0.zip','w',compression=zipfile.ZIP_DEFLATED) as z:
        z.writestr('manifest.csv',csv_bytes([['来源','相对文件','字节','SHA256'],*manifest]))
        z.writestr('baseline.json',json.dumps(meta,ensure_ascii=False))
        for k,v in rows.items():
            z.writestr(k+'.csv',csv_bytes([['版本线索','分类','条目','参考或线索','重建或证据'],*v]))
    seal.validate(root,q,out)
    payload=json.dumps([meta,rows],ensure_ascii=False,separators=(',',':')).encode()
    data=base64.b64encode(gzip.compress(payload,mtime=0)).decode()
    (out/'8801-P0.html').write_text((HERE/'board.html').read_text().replace('__PAYLOAD__',data))


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    for arg in ('root','release','out'):
        parser.add_argument(arg,type=Path)
    args=parser.parse_args()
    build(args.root,args.release,args.out)
