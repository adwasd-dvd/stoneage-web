"""Prevent accidental mixing of releases or separately produced evidence."""
import hashlib
import json
import subprocess
import sys
from pathlib import Path

TOOL = Path(__file__).resolve().parent
GROUPS = {'collect':['catalog.tsv','dispatch.tsv','exchanges.tsv','manuals.tsv','templates.csv','runtime.json'],
          'verify':['p1.log']}


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def filetree(root):
    return {str(f.relative_to(root)):digest(f) for f in sorted(root.rglob('*')) if f.is_file()}


def inputs(root, q):
    commit = (TOOL/'baseline').read_text().strip()
    pkg = q/'pkg'
    pin = json.loads((TOOL/'pins.json').read_text())
    for filename, expected in pin.items():
        if digest(pkg/filename)!=expected:
            raise ValueError(filename)
    for filename in ('GAMEDATA.SHA256SUMS','SHA256SUMS'):
        for row in (pkg/filename).read_text().splitlines():
            h, rel = row.split(None,1)
            if digest(pkg/rel)!=h:
                raise ValueError(rel)
    # Audit only the three source directories used by this tool.
    dirs = ['server','client','proto']
    tree = subprocess.check_output(['git','-C',str(root/'development'),'ls-tree','-rz',commit,*dirs])
    expected = {}
    for entry in tree.split(b'\0')[:-1]:
        meta, path = entry.split(b'\t',1)
        expected[path.decode()] = meta.split()[-1].decode()
    actual = {}
    for folder in dirs:
        for p in (q/'source'/folder).rglob('*'):
            if p.is_symlink():
                raise ValueError('unexpected symlink')
            if p.is_file():
                raw = p.read_bytes()
                actual[str(p.relative_to(q/'source'))] = hashlib.sha1(b'blob %d\0'%len(raw)+raw).hexdigest()
    if expected != actual:
        raise ValueError('source differs from audited commit')
    ref = json.dumps(filetree(root/'docs/ok-gmsv-data'),sort_keys=True).encode()
    return {'commit':commit, 'reference':hashlib.sha256(ref).hexdigest(),
            'functions':digest(root/'docs/gmsv-code/function.c'), 'game':filetree(pkg/'gamedata'), 'client':filetree(pkg/'client'),'pins':pin}


def evidence(group, out, current):
    tools = [group+'.sh']+(['snapshot.go.txt'] if group=='collect' else [])
    return {'inputs':current, 'tools':{f:digest(TOOL/f) for f in tools},
            'outputs':{f:digest(out/f) for f in GROUPS[group]}}


def validate(root,q,out):
    current = inputs(root,q)
    for name in GROUPS:
        if json.loads((out/(name+'.json')).read_text()) != evidence(name,out,current):
            raise ValueError('rerun '+name+'.sh')


if __name__ == '__main__':
    op, group, r, release, d = sys.argv[1:]
    out = Path(d)
    current = inputs(Path(r),Path(release))
    before = out/(group+'.input')
    if op=='start':
        before.write_text(json.dumps(current))
    elif op=='finish' and current==json.loads(before.read_text()):
        (out/(group+'.json')).write_text(json.dumps(evidence(group,out,current)))
    else:
        raise ValueError('inputs changed during '+group)
