#!/usr/bin/env python3
"""造一份合成留存目录和登记文件，供试跑与自测（#2705）。不是任何真实任务的结果。

  python3 -B sample.py 新目录 [origins|trio-open|origins,trio-open]

日志由 scripts/simlines/test_simlines.py 的 events 生成，每组 900 虚拟秒。
"""
import sys
sys.dont_write_bytecode = True
import hashlib, json
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'simlines'))
import simlines
from test_simlines import events


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def lines_of(log):
    return b''.join(json.dumps(x).encode() + b'\n' for x in log)


def save(path, got):
    path.write_text(json.dumps(got, ensure_ascii=False) + '\n', encoding='utf-8')


def make(root, names=('origins',), logs=None, codes=None, slots=1):
    """写出 root/kept 和 root/expect.json。logs、codes 可替换某条线的日志字节和退出码。"""
    kept = Path(root) / 'kept'
    kept.mkdir(parents=True)
    task, program = {'id': '0' * 16, 'sha': 'a' * 40, 'actor': 'QA', 'mode': f"sim:{slots}:{','.join(names)}", 'pr': 0}, sha(b'program')
    got = []
    for name in names:
        raw = (logs or {}).get(name, lines_of(events(name)))
        code = (codes or {}).get(name, 0)
        (kept / name).mkdir()
        (kept / name / 'test.json').write_bytes(raw)
        report = simlines.read_events(raw.splitlines())
        groups, invalid, status = simlines.judge(name, report, code)
        clocks = [g['virtual_seconds'] for g in groups]
        got.append({'line': name, 'status': status, 'executed': True, 'stage': 'done', 'exit': code, 'pass': report['pass'],
                    'fail': report['fail'], 'skip': report['skip'], 'invalid': invalid, 'exp_rate': simlines.LINES[name]['rate'],
                    'seed': simlines.LINES[name]['seed'], 'virtual_seconds': None if None in clocks else sum(clocks),
                    'groups': groups, 'log_sha256': sha(raw)})
    summary = {'sha': task['sha'], 'sha_verified': False, 'slots_held': slots, **simlines.settle(got), 'build_exit': 0,
               'lines': got, 'program_sha256': program}
    save(kept / 'summary.json', summary)
    (kept / 'task.log').write_bytes(b'synthetic task log\n')
    log = sha((kept / 'task.log').read_bytes())
    save(kept / 'receipt.json', {**task, 'status': summary['status'], 'exit': 0 if summary['status'] == 'passed' else 1, 'log_sha256': log})
    save(kept / 'runtime.json', {'id': task['id'], 'sha': task['sha'], 'task_log_sha256': log, 'commit_checked': True,
                                 'simlines_sha256': simlines.sha256(simlines.__file__), 'status_source': 'simlines.judge'})
    save(Path(root) / 'expect.json', {**task, 'task_log_sha256': log, 'program_sha256': program,
                                     'line_log_sha256': {x['line']: x['log_sha256'] for x in got},
                                     'runtime_sha256': sha((kept / 'runtime.json').read_bytes())})


if __name__ == '__main__':
    if len(sys.argv) not in (2, 3) or Path(sys.argv[1]).exists():
        sys.exit(__doc__)
    make(sys.argv[1], tuple((sys.argv[2:] or ['origins'])[0].split(',')))
    print('已写出合成样例')
