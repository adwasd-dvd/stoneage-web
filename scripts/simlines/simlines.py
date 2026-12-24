#!/usr/bin/env python3
"""虚拟时钟长跑的固定测试线与回执（#2700）。

  simlines.py list
  simlines.py run 线名 [线名...] --sha 完整SHA --out 新目录 --slots-held N
  simlines.py summarize test.json        读 go test -json 日志，列出失败与跳过原因

本程序不取锁，也不证明锁。--slots-held 由已持有项目共享测试锁的执行器填写，
同时运行的线数不超过它。退出码 0 通过，1 用例失败，2 证据不足，不得计为通过。
"""
import argparse, concurrent.futures as cf, hashlib, json, os, re, signal, subprocess, sys, threading, time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PACKAGE = 'internal/world'
DATA = ('STONEAGE_TEST_DATA', 'STONEAGE_FISHING_AREA_TEST_DATA')
FINISHED = r'^STEP .* lv=140 .* state=done'
# 每条线：用例、必须通过的子用例、必须出现的输出、时限（分钟）、经验倍率、用例源码里的固定种子。
LINES = {
    'origins': dict(test='TestTrainingOrigins', subs=('0', '2', '3'), must=(r'^START rate=3 lv=1 ',), minutes=240,
                    rate=3, seed='2519,2520', about='另三个出生地筹资并接入渔村'),
    'route': dict(test='TestAcceleratedTrainingRoute', subs=(), must=(r'^START rate=300 lv=1 ', FINISHED), minutes=240,
                  rate=300, seed='2519,2520', about='300 倍经验走完整条练级路线，不能用来判断经济'),
    'dual-fast': dict(test='TestAcceleratedDualPetTraining', subs=('0', '1', '2'), must=(r'^PAIR .*rate=300 ',), minutes=240,
                      rate=300, seed='2567,1-3', about='300 倍经验双宠练级三组'),
    'trio-open': dict(test='TestTrioOpening', subs=('0', '1', '2'), must=(r'^PAIR .*rate=3 ', r'^EVENT autonomous start '),
                      minutes=240, rate=3, seed='2567,1-3', about='新居民自主启动人宠同练至 25 级'),
    'career': dict(test='TestPureTrainingCareer', subs=(), must=(r'^START rate=3 lv=1 gold=100 ', FINISHED), minutes=360,
                   rate=3, seed='2519,2520', about='正常 3 倍经验从 1 级到 140 级'),
}


def sha256(path):
    with open(path, 'rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def read_events(lines):
    """汇总 go test -json。没有结束的用例和非 JSON 行都算证据不足。"""
    ends, packages, text, invalid = {}, {}, {}, []
    noise = 0
    for raw in lines:
        if not raw.strip():
            continue
        try:
            event = json.loads(raw)
            action = event['Action']
        except (ValueError, KeyError, TypeError):
            noise += 1
            continue
        package, test = event.get('Package', ''), event.get('Test')
        if action == 'build-fail':
            invalid.append('编译失败')
        elif test is None:
            if action in ('pass', 'fail', 'skip'):
                packages[package] = action
        elif action == 'run':
            ends.setdefault((package, test), 'unfinished')
        elif action == 'output':
            # 只留跳过说明要用的开头几行，长跑日志不整份进内存。
            kept = text.setdefault((package, test), [])
            line = event.get('Output', '').strip()
            if len(kept) < 5 and line and not line.startswith(('===', '---')):
                kept.append(line)
        elif action in ('pass', 'fail', 'skip'):
            ends[package, test] = action
    if noise:
        invalid.append(f'{noise} 行不是 JSON')
    if not packages:
        invalid.append('没有包级结果，日志可能被截断')
    if not ends:
        invalid.append('没有用例运行')
    names = {k: [key for key, v in ends.items() if v == k] for k in ('pass', 'fail', 'skip', 'unfinished')}
    if names['unfinished']:
        invalid.append(f"{len(names['unfinished'])} 个用例没有结束")
    failed = [test for _, test in names['fail']] + [f'包 {p}' for p, v in packages.items() if v == 'fail' and
              not any(key[0] == p for key in names['fail'])]
    skipped = []
    for key in names['skip']:
        reason = re.sub(r'^\S+\.go:\d+: ', '', ' '.join(text.get(key, [])))
        skipped.append({'test': key[1], 'reason': reason[:160] or '没有写原因'})
    return {'pass': len(names['pass']), 'fail': len(names['fail']), 'skip': len(skipped), 'failed': failed,
            'skipped': skipped, 'invalid': invalid, 'passed': {test for _, test in names['pass']}}


def judge(line, report, output, code):
    """定向线不允许跳过，也不允许缺子用例或缺少起止证据。"""
    spec = LINES[line]
    invalid = list(report['invalid'])
    for test in (spec['test'], *(f"{spec['test']}/{s}" for s in spec['subs'])):
        if test not in report['passed'] and test not in report['failed']:
            invalid.append(f'{test} 没有通过或失败结果')
    if report['skip']:
        invalid.append(f"{report['skip']} 个用例被跳过")
    if not report['failed']:
        if code:
            invalid.append(f'没有失败用例但退出码为 {code}')
        invalid += [f'缺少输出 {p}' for p in spec['must'] if not re.search(p, output, re.M)]
    elif code == 0:
        invalid.append('有失败用例但退出码为 0')
    return invalid, 'invalid' if invalid else 'failed' if report['failed'] else 'passed'


def reap(proc):
    """等进程结束，返回退出码和峰值内存（MiB，Linux 的 ru_maxrss 单位为 KiB）。"""
    _, status, usage = os.wait4(proc.pid, 0)
    proc.returncode = os.waitstatus_to_exitcode(status)
    return proc.returncode, round(usage.ru_maxrss / 1024)


def environment(out):
    keep = ('PATH', 'HOME', 'LANG', 'GOCACHE', 'GOMODCACHE', 'GOPATH', 'GOROOT', 'GOTOOLCHAIN', 'GOPROXY', 'GOFLAGS', 'GOSUMDB')
    env = {k: os.environ[k] for k in keep if k in os.environ}
    for name in DATA:
        path = Path(os.environ.get(name) or '/nonexistent')
        if not path.is_dir():
            sys.exit(f'缺少数据目录 {name}')
        env[name] = str(path.resolve())
    env.update(STONEAGE_TRAINING_CAREER='1', TMPDIR=str(out))
    return env


def commit_state(root, sha):
    """核对提交。隔离副本可能没有 .git，此时照实写未核。"""
    def git(*args):
        return subprocess.run(('git', '-C', root, *args), capture_output=True, text=True)
    head = git('rev-parse', '--show-toplevel', 'HEAD')
    if head.returncode or Path(head.stdout.split('\n')[0]).resolve() != Path(root).resolve():
        return False
    if head.stdout.split()[-1] != sha:
        sys.exit('工作树提交与 --sha 不符')
    if git('status', '--porcelain').stdout.strip():
        sys.exit('工作树有未提交改动')
    return True


def run_line(line, binary, package_dir, out, env):
    spec, where = LINES[line], out / line
    where.mkdir()
    env = {**env, 'TMPDIR': str(where)}
    command = [str(binary), '-test.v=test2json', '-test.parallel=1', '-test.count=1',
               f"-test.timeout={spec['minutes']}m", '-test.run', f"^{spec['test']}$"]
    began = time.monotonic()
    log, plain = where / 'test.json', where / 'output.txt'
    with log.open('wb') as events, plain.open('wb') as raw, (where / 'stderr.txt').open('wb') as err:
        convert = subprocess.Popen(['go', 'tool', 'test2json', '-t', '-p', PACKAGE], stdin=subprocess.PIPE,
                                   stdout=events, stderr=err, env=env)
        test = subprocess.Popen(command, cwd=package_dir, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                env=env, start_new_session=True)
        # Go 自带时限；多留两分钟，进程卡死时仍能收回锁。
        watchdog = threading.Timer(spec['minutes'] * 60 + 120, lambda: os.killpg(test.pid, signal.SIGKILL))
        watchdog.start()
        try:
            for chunk in test.stdout:
                raw.write(chunk)
                convert.stdin.write(chunk)
            code, peak = reap(test)
        finally:
            watchdog.cancel()
            test.stdout.close()
            convert.stdin.close()
            convert.wait()
    seconds = round(time.monotonic() - began)
    with log.open() as f:
        report = read_events(f)
    output = plain.read_text(errors='replace').replace('\x16', '')
    invalid, status = judge(line, report, output, code)
    steps = re.findall(r'^STEP s=(\d+) .*$', output, re.M)
    last = re.findall(r'^(?:STEP|PETS) .*$', output, re.M)
    return {'line': line, 'status': status, 'exit': code, 'pass': report['pass'], 'fail': report['fail'],
            'skip': report['skip'], 'failed': report['failed'][:5], 'skipped': report['skipped'][:5], 'invalid': invalid[:5],
            'exp_rate': spec['rate'], 'seed': spec['seed'], 'seconds': seconds, 'peak_mib': peak,
            'virtual_seconds': int(steps[-1]) if steps else None, 'last': last[-1][:200] if last else None,
            'log_sha256': sha256(log)}


def run(names, sha, out, slots, root=ROOT):
    if not re.fullmatch('[0-9a-f]{40}', sha):
        sys.exit('需要完整提交 SHA')
    if not 1 <= slots <= 3:
        sys.exit('须先由执行器持有共享测试锁，再用 --slots-held 填 1 至 3')
    if len(set(names)) != len(names):
        sys.exit('线名重复')
    verified = commit_state(root, sha)
    server, out = Path(root) / 'server', Path(out).resolve()
    if out.is_relative_to(Path(root).resolve()):
        sys.exit('输出目录不能放在工作树里')
    os.umask(0o077)
    out.mkdir()
    env = environment(out)
    # 只编译一次，各线共用同一个程序。编译仍为 -p 1。
    binary, began = out / 'world.test', time.monotonic()
    with (out / 'build.txt').open('wb') as log:
        build = subprocess.Popen(['go', 'test', '-p', '1', '-c', '-o', str(binary), './' + PACKAGE], cwd=server,
                                 stdout=log, stderr=subprocess.STDOUT, env=env)
        code, peak = reap(build)
    summary = {'sha': sha, 'sha_verified': verified, 'build_exit': code, 'build_seconds': round(time.monotonic() - began),
               'build_peak_mib': peak, 'slots_held': slots, 'lines': []}
    if code == 0 and binary.is_file():
        summary['program_sha256'] = sha256(binary)
        with cf.ThreadPoolExecutor(min(slots, len(names))) as pool:
            summary['lines'] = list(pool.map(lambda n: run_line(n, binary, server / PACKAGE, out, env), names))
        binary.unlink()
    states = {x['status'] for x in summary['lines']}
    summary['status'] = 'invalid' if not states or 'invalid' in states else 'failed' if 'failed' in states else 'passed'
    (out / 'summary.json').write_text(json.dumps(summary, ensure_ascii=False, indent=1) + '\n')
    return summary


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest='mode', required=True)
    sub.add_parser('list')
    r = sub.add_parser('run')
    r.add_argument('names', nargs='+', choices=LINES)
    r.add_argument('--sha', required=True)
    r.add_argument('--out', required=True)
    r.add_argument('--slots-held', type=int, default=0)
    s = sub.add_parser('summarize')
    s.add_argument('log')
    a = p.parse_args()
    if a.mode == 'list':
        print(json.dumps(LINES, ensure_ascii=False, indent=1))
        return 0
    if a.mode == 'run':
        summary = run(a.names, a.sha, a.out, a.slots_held)
        print(json.dumps(summary, ensure_ascii=False))
        return {'passed': 0, 'failed': 1}.get(summary['status'], 2)
    with open(a.log) as f:
        report = read_events(f)
    del report['passed']
    print(json.dumps(report, ensure_ascii=False, indent=1))
    return 2 if report['invalid'] else 1 if report['failed'] else 0


if __name__ == '__main__':
    sys.exit(main())
