#!/usr/bin/env python3
"""虚拟时钟长跑的固定测试线与回执（#2700）。

  simlines.py list
  simlines.py run 线名 [线名...] --sha 完整SHA --out 新目录 --slots-held N
  simlines.py summarize test.json        读 go test -json 日志，核对完整性并列出失败与跳过原因

本程序不取锁，也不证明锁。--slots-held 由已持有项目共享测试锁的执行器填写，
同时运行的线数不超过它。退出码 0 通过，1 用例失败，2 证据不足或未执行，不得计为通过。
"""
import argparse, concurrent.futures as cf, contextlib, hashlib, json, os, re, signal, subprocess, sys, threading, time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PACKAGE = 'internal/world'
DATA = ('STONEAGE_TEST_DATA', 'STONEAGE_FISHING_AREA_TEST_DATA')
GROWN = r'(?:2[5-9]|[3-9]\d|1\d\d)'  # 25 级及以上
STATE = r'(?:(?! state=).)* state='  # 只认第一个 state=，后面的自由文字不算
FINISHED = rf'^STEP s=(\d+) lv=140 {STATE}done '
LOGGED = re.compile(r'(?:^|\s{4})([\w.-]+\.go:\d+): (.*)')  # t.Log、t.Skip 等写出的行
# 每条线：用例、子用例（空串为用例本身）、每组须依次出现的输出、时限（分钟）、经验倍率、源码里的固定种子。
# proof 的 {i} 换成子用例名。最后一条须匹配该组最后的进度，写了几行就对几行，括号里是虚拟秒数。
LINES = {
    'origins': dict(test='TestTrainingOrigins', subs=('0', '2', '3'), minutes=240, rate=3, seed='2519,2520',
                    proof=(r'^START rate=3 lv=1 ', r'^LEDGER spent=', rf'^STEP s=(\d+) {STATE}(?:running|done) '),
                    about='另三个出生地筹资并接入渔村'),
    'route': dict(test='TestAcceleratedTrainingRoute', subs=('',), minutes=240, rate=300, seed='2519,2520',
                  proof=(r'^START rate=300 lv=1 ', FINISHED), about='300 倍经验走完整条练级路线，不能用来判断经济'),
    'dual-fast': dict(test='TestAcceleratedDualPetTraining', subs=('0', '1', '2'), minutes=240, rate=300, seed='2567,1-3',
                      proof=(r'^PAIR build={i} rate=300 ', rf'^PETS i={{i}} s=(\d+) lv=140/140 {STATE}done '),
                      about='300 倍经验双宠练级三组'),
    'trio-open': dict(test='TestTrioOpening', subs=('0', '1', '2'), minutes=240, rate=3, seed='2567,1-3',
                      proof=(r'^PAIR build={i} rate=3 ', r'^EVENT autonomous start ',
                             # 人和两宠须在同一时刻达标。
                             rf'^STEP i={{i}} s=(\d+) lv={GROWN} .*\nPETS i={{i}} s=\1 lv={GROWN}/{GROWN} {STATE}running '),
                      about='新居民自主启动人宠同练至 25 级'),
    'career': dict(test='TestPureTrainingCareer', subs=('',), minutes=360, rate=3, seed='2519,2520',
                   proof=(r'^START rate=3 lv=1 gold=100 ', FINISHED), about='正常 3 倍经验从 1 级到 140 级'),
}
# go test -json 与 go build -json 的全部动作和必需字段。换 Go 版本后出现新动作时按不合法处理，核对后再加。
ACTIONS = {
    'start': ('Package',), 'output': ('Package', 'Output'), 'pass': ('Package',), 'fail': ('Package',), 'skip': ('Package',),
    **dict.fromkeys(('run', 'pause', 'cont', 'bench', 'attr'), ('Package', 'Test')), 'artifacts': ('Package', 'Test', 'Path'),
    'build-output': ('ImportPath', 'Output'), 'build-fail': ('ImportPath',),
}
TEXT = ('Time', 'Action', 'Package', 'Test', 'Output', 'OutputType', 'FailedBuild', 'Key', 'Value', 'Path', 'ImportPath')
OUTPUT_TYPES = ('', 'frame', 'error', 'error-continue')  # 可以不写
PROGRESS = ('START ', 'PAIR ', 'EVENT autonomous ', 'LEDGER spent=', 'STEP ', 'PETS ')


class Blocked(Exception):
    """用例还没运行就停下。reason 不含路径、命令输出和请求里的原文。"""

    def __init__(self, stage, reason):
        super().__init__(reason)
        self.receipt = {'status': 'blocked', 'executed': False, 'stage': stage, 'reason': reason}


class Parser(argparse.ArgumentParser):
    def error(self, message):  # 原消息会带出请求原文
        raise Blocked('arguments', '参数不合法，见 --help')


def sha256(path):
    with open(path, 'rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def unique(pairs):
    if len(dict(pairs)) != len(pairs):
        raise ValueError('重复的键')
    return dict(pairs)


def not_json(text):
    raise ValueError(f'{text} 不是 JSON')


def legal(event):
    """核对动作、必需字段、类型和耗时范围。Go 不写 null、空的包名用例名，也不写孤立代理字符。"""
    if not isinstance(event, dict) or not isinstance(event.get('Action'), str) or event['Action'] not in ACTIONS:
        return False
    if any(k in event and (not isinstance(event[k], str) or re.search('[\ud800-\udfff]', event[k])) for k in TEXT):
        return False
    if any(event.get(k) == '' for k in ('Package', 'Test')):
        return False
    if event['Action'] == 'artifacts' and event.get('Path') == '':  # 只看结构，不读取路径
        return False
    if event['Action'] == 'output' and event.get('OutputType', '') not in OUTPUT_TYPES:
        return False
    elapsed = event.get('Elapsed', 0)  # 可以不写；写了须非负，且不超出 float64
    if type(elapsed) not in (int, float) or not 0 <= elapsed <= sys.float_info.max:
        return False
    alone = event['Action'] == 'start' or event['Action'].startswith('build-')
    return all(k in event for k in ACTIONS[event['Action']]) and not (alone and 'Test' in event)


def read_events(lines):
    """汇总 go test -json。每个包和用例都须有开始和终态，否则算证据不足。

    用例的任何事件都须落在它的开始和终态之间，包结束后不再接受该包的事件。
    不合法的事件只计数，不采信也不回显。整包缺失从日志里看不出来，须由执行器核对任务终态和日志摘要。
    """
    ends, packages, last_log, progress, partial, invalid = {}, {}, {}, {}, {}, []
    noise = illegal = repeated = headless = late = stray = 0
    broken = False
    for raw in lines:
        if not raw.strip():
            continue
        try:
            event = json.loads(raw, object_pairs_hook=unique, parse_constant=not_json)
        except (ValueError, RecursionError):
            noise += 1
            continue
        if not legal(event):
            illegal += 1
            continue
        action = event['Action']
        broken = broken or action == 'build-fail' or bool(event.get('FailedBuild'))
        if action.startswith('build-'):
            continue
        package, test = event['Package'], event.get('Test')
        key = package if test is None else (package, test)
        table = packages if test is None else ends
        starting = action == ('start' if test is None else 'run')
        late += package in packages and packages[package] in ('pass', 'fail', 'skip') and not starting
        if starting:
            repeated += key in table
            # 重复运行时保留先前的失败。
            if table.get(key) != 'fail':
                table[key] = 'unfinished'
            if test is not None:
                late += packages.setdefault(package, 'headless') in ('pass', 'fail', 'skip')
                # 子用例名本身可以含斜杠，所以只核最外层用例。
                stray += '/' in test and (package, test.split('/')[0]) not in ends
        elif action in ('pass', 'fail', 'skip'):
            headless += table.get(key, 'headless') == 'headless'
            repeated += table.get(key) in ('pass', 'fail', 'skip')
            if table.get(key) != 'fail':
                table[key] = action
        else:
            packages.setdefault(package, 'headless')
            stray += test is not None and ends.get(key) != 'unfinished'
            if action != 'output' or test is None:
                continue
            # 一行可能分成几个事件。只留最后一条日志和进度行，长跑日志不整份进内存。
            line = partial.pop(key, '') + event['Output']
            if not line.endswith('\n'):
                partial[key] = line
                continue
            logged, wrapped, line = LOGGED.search(line), line.startswith(' ' * 8), line.strip()
            if logged:
                last_log[key] = logged.groups()
            elif wrapped and last_log.get(key):
                at, said = last_log[key]
                last_log[key] = at, f'{said} {line}'[:200]
            elif line and not line.startswith(('=== ', '--- ')):
                last_log[key] = None  # 其他输出，不能当跳过原因
            if line.startswith(PROGRESS):
                progress.setdefault(key, []).append(line + ' ')
    names = {k: [key for key, v in ends.items() if v == k] for k in ('pass', 'fail', 'skip', 'unfinished')}
    open_packages = [p for p, v in packages.items() if v in ('unfinished', 'headless')]
    if broken:
        invalid.append('编译失败')
    for count, why in ((noise, '行不是 JSON'), (illegal, '个事件不合法'), (len(open_packages), '个包没有完整的开始和结束'),
                       (len(names['unfinished']), '个用例没有结束'), (headless, '个终态没有对应的开始'),
                       (repeated, '个包或用例重复'),
                       (late, '个事件在包结束之后'), (stray, '个用例事件不在开始和终态之间')):
        if count:
            invalid.append(f'{count} {why}')
    if not packages:
        invalid.append('没有包级结果')
    if not ends:
        invalid.append('没有用例运行')
    # 同名用例可以在不同包里，名字都带包。
    failed = [f'{p}.{test}' for p, test in names['fail']]
    failed += [f'包 {p}' for p, v in packages.items() if v == 'fail' and not any(key[0] == p for key in names['fail'])]
    skipped = []
    for key in names['skip']:
        at, reason = last_log.get(key) or (None, '')
        skipped.append({'package': key[0], 'test': key[1], 'reason': reason[:160] or '未知', 'at': at})
    return {'packages': len(packages), 'pass': len(names['pass']), 'fail': len(names['fail']), 'skip': len(skipped),
            'failed': failed, 'skipped': skipped, 'invalid': invalid, 'ends': ends, 'progress': progress}


def check_group(spec, sub, rows):
    """核对一组自己的输出，返回虚拟秒数、最后进度和缺少的证据。"""
    proof = [p.replace('{i}', sub) for p in spec['proof']]
    at, missing, found = 0, None, None
    for pattern in proof[:-1]:
        at = next((n + 1 for n, row in enumerate(rows) if n >= at and re.search(pattern, row)), None)
        if at is None:
            missing = pattern
            break
    steps = [n for n, row in enumerate(rows) if row.startswith(('STEP ', 'PETS '))]
    if missing is None:
        first = len(rows) - 1 - proof[-1].count(r'\n')
        found = re.search(proof[-1], '\n'.join(rows[first:])) if steps and first >= at else None
        if not found or int(found[1]) <= 0:
            missing = proof[-1]
    seconds = re.search(r' s=(\d+) ', rows[steps[-1]]) if steps else None
    return {'group': sub or spec['test'], 'virtual_seconds': int(seconds[1]) if seconds else None,
            'last': rows[steps[-1]].strip()[:200] if steps else None}, missing


def judge(line, report, code):
    """定向线不允许跳过。每个子用例都须有自己的结果和起止证据，不能互相顶替。"""
    spec, invalid, groups = LINES[line], list(report['invalid']), []
    names = {s: f"{spec['test']}/{s}" if s else spec['test'] for s in spec['subs']}
    for test in dict.fromkeys((spec['test'], *names.values())):
        if report['ends'].get((PACKAGE, test)) not in ('pass', 'fail'):
            invalid.append(f'{test} 没有通过或失败结果')
    if report['skip']:
        invalid.append(f"{report['skip']} 个用例被跳过")
    # 本线只运行这些用例。多出的组即使带着像样的证据，也说明目录与源码不符。
    known = {(PACKAGE, test) for test in (spec['test'], *names.values())}
    invalid += [f'不在固定目录里的用例 {package}.{test}'[:200] for package, test in report['ends'] if (package, test) not in known]
    for sub, test in names.items():
        group, missing = check_group(spec, sub, report['progress'].get((PACKAGE, test), []))
        group['result'] = report['ends'].get((PACKAGE, test))
        groups.append(group)
        # 失败的组本来就走不到终点，只有报通过的组要有完整证据。
        if missing and group['result'] == 'pass':
            invalid.append(f'{test} 缺少输出 {missing}')
    if not report['failed'] and code:
        invalid.append(f'没有失败用例但退出码为 {code}')
    if report['failed'] and code == 0:
        invalid.append('有失败用例但退出码为 0')
    return groups, invalid, 'invalid' if invalid else 'failed' if report['failed'] else 'passed'


def reap(proc):
    """等进程结束，返回退出码和峰值内存（MiB，Linux 的 ru_maxrss 单位为 KiB）。"""
    # returncode 只在确实收回后才写，出错时据此判断进程是否还在。
    _, status, usage = os.wait4(proc.pid, 0)
    proc.returncode = os.waitstatus_to_exitcode(status)
    return proc.returncode, round(usage.ru_maxrss / 1024)


def environment(out):
    keep = ('PATH', 'HOME', 'LANG', 'GOCACHE', 'GOMODCACHE', 'GOPATH', 'GOROOT', 'GOTOOLCHAIN', 'GOPROXY', 'GOFLAGS', 'GOSUMDB')
    env = {k: os.environ[k] for k in keep if k in os.environ}
    for name in DATA:
        path = Path(os.environ.get(name) or '/nonexistent')
        if not path.is_dir():
            raise Blocked('data', f'缺少数据目录 {name}')
        env[name] = str(path.resolve())
    env.update(STONEAGE_TRAINING_CAREER='1', TMPDIR=str(out))
    return env


def commit_state(root, sha):
    """核对提交，查不清就拒绝。没有 .git 的隔离副本照实写未核。"""
    root = Path(root).resolve()
    if not (root / '.git').exists():
        return False

    def git(*args):
        try:
            got = subprocess.run(('git', '-C', root, *args), capture_output=True, text=True)
        except OSError:
            got = None
        if got is None or got.returncode:
            raise Blocked('commit', f'git {args[0]} 失败，无法核对提交')
        return got.stdout.strip()
    if Path(git('rev-parse', '--show-toplevel')).resolve() != root or git('rev-parse', 'HEAD') != sha:
        raise Blocked('commit', '工作树提交与 --sha 不符')
    if git('status', '--porcelain', '--untracked-files=all'):
        raise Blocked('commit', '工作树有未提交改动')
    return True


def run_line(line, binary, package_dir, out, env, receipt):
    """跑一条线，边走边更新 receipt。executed 为 None 表示不知道进程是否启动过。"""
    spec, where = LINES[line], out / line
    where.mkdir()
    env = {**env, 'TMPDIR': str(where)}
    command = [str(binary), '-test.v=test2json', '-test.parallel=1', '-test.count=1',
               f"-test.timeout={spec['minutes']}m", '-test.run', f"^{spec['test']}$"]
    began = time.monotonic()
    log, plain, errors = where / 'test.json', where / 'output.txt', where / 'stderr.txt'
    with plain.open('wb') as raw:
        receipt['executed'] = None
        try:
            test = subprocess.Popen(command, cwd=package_dir, stdout=raw, stderr=subprocess.STDOUT, env=env,
                                    start_new_session=True)
        except OSError:  # 系统拒绝启动，用例没有运行
            receipt['executed'] = False
            raise
        receipt.update(executed=True, stage='run', status='invalid')

        def stop():
            with contextlib.suppress(ProcessLookupError):
                os.killpg(test.pid, signal.SIGKILL)
        # Go 自带时限；多留两分钟，进程卡死时仍能收回锁。
        watchdog = threading.Timer(spec['minutes'] * 60 + 120, stop)
        try:
            watchdog.start()
            code, peak = reap(test)
        finally:
            watchdog.cancel()
            if test.returncode is None:  # 没等到结果就出错，不能让它在锁外继续跑
                stop()
                test.wait()
    receipt.update(stage='report', exit=code, seconds=round(time.monotonic() - began), peak_mib=peak)
    with plain.open('rb') as raw, log.open('wb') as events, errors.open('wb') as err:
        convert = subprocess.run(['go', 'tool', 'test2json', '-p', PACKAGE], stdin=raw, stdout=events, stderr=err, env=env)
    with log.open('rb') as f:
        report = read_events(f)
    if convert.returncode:
        report['invalid'].append(f'日志转换失败，退出码 {convert.returncode}')
    groups, invalid, status = judge(line, report, code)
    clocks = [g['virtual_seconds'] for g in groups]
    receipt.update({'pass': report['pass'], 'fail': report['fail'],
                    'skip': report['skip'], 'failed': report['failed'][:5], 'skipped': report['skipped'][:5], 'invalid': invalid[:8],
                    'exp_rate': spec['rate'], 'seed': spec['seed'],
                    'virtual_seconds': None if None in clocks else sum(clocks), 'groups': groups,
                    'output_sha256': sha256(plain), 'log_sha256': sha256(log)})
    receipt.update(stage='done', status=status)


def attempt(receipt, *args):
    """一条线出错只记在自己的回执里，不影响其他线。"""
    try:
        run_line(receipt['line'], *args, receipt)
    except Exception as error:
        receipt.update(status='blocked' if receipt['executed'] is False else 'invalid', reason=type(error).__name__)


def settle(lines):
    """由各线回执得出总状态。有一条没跑成，就不能算通过或只算用例失败。"""
    ran, states = [x['executed'] for x in lines], {x['status'] for x in lines}
    executed = True if True in ran else None if None in ran else False
    if len(states) == 1:
        status = states.pop()
    else:
        status = 'failed' if states == {'passed', 'failed'} else 'invalid'
    got = {'executed': executed, 'stage': 'start' if executed is False else 'run', 'status': status}
    return got if executed is not False else {**got, 'reason': lines[0].get('reason', '未执行')}


def run(names, sha, out, slots, root=ROOT):
    if not re.fullmatch('[0-9a-f]{40}', sha):
        raise Blocked('arguments', '需要完整提交 SHA')
    if not 1 <= slots <= 3:
        raise Blocked('arguments', '须先由执行器持有共享测试锁，再用 --slots-held 填 1 至 3')
    if len(set(names)) != len(names):
        raise Blocked('arguments', '线名重复')
    verified = commit_state(root, sha)
    server, asked, out = Path(root) / 'server', Path(out), Path(out).resolve()
    if out.is_relative_to(Path(root).resolve()):
        raise Blocked('output', '输出目录不能放在工作树里')
    os.umask(0o077)
    try:
        if asked.is_symlink():
            raise FileExistsError
        out.mkdir()
    except OSError:
        raise Blocked('output', '输出目录须是新目录，且上级目录已存在、可写') from None
    # 从这里起目录归本次运行所有，能写盘就写摘要。
    summary = {'sha': sha, 'sha_verified': verified, 'slots_held': slots, 'executed': False, 'stage': 'build', 'lines': []}
    try:
        env = environment(out)
        # 只编译一次，各线共用同一个程序。编译仍为 -p 1。
        binary, began = out / 'world.test', time.monotonic()
        with (out / 'build.txt').open('wb') as log:
            try:
                build = subprocess.Popen(['go', 'test', '-p', '1', '-c', '-o', str(binary), './' + PACKAGE], cwd=server,
                                         stdout=log, stderr=subprocess.STDOUT, env=env)
            except OSError:
                raise Blocked('build', '无法启动 go') from None
            code, peak = reap(build)
        summary.update(build_exit=code, build_seconds=round(time.monotonic() - began), build_peak_mib=peak)
        if code or not binary.is_file():
            summary.update(status='invalid', reason='编译失败')
        else:
            # 每条线先记为未执行，跑到哪一步就更新到哪一步。
            lines = [{'line': n, 'status': 'blocked', 'executed': False, 'stage': 'start'} for n in names]
            summary.update(stage='start', lines=lines)
            summary['program_sha256'] = sha256(binary)
            try:
                with cf.ThreadPoolExecutor(min(slots, len(names))) as pool:
                    list(pool.map(lambda x: attempt(x, binary, server / PACKAGE, out, env), lines))
            finally:
                summary.update(settle(lines))
            binary.unlink()
    except Blocked as stop:
        summary.update(stop.receipt)
    except Exception as error:  # 例如磁盘写满。executed、stage 和各线回执保留已走到的位置
        summary.update(status='invalid', reason=type(error).__name__)
    try:  # 先写临时文件，不留半份摘要
        (out / 'summary.tmp').write_text(json.dumps(summary, ensure_ascii=False, indent=1) + '\n', encoding='utf-8')
        (out / 'summary.tmp').replace(out / 'summary.json')
    except OSError as error:  # 标准输出仍交回已有结果
        summary.update(status='invalid', reason=f'摘要写不进磁盘 {type(error).__name__}')
    return summary


def command():
    p = Parser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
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
    # 摘要和判读用同一次读到的内容。
    digest = hashlib.sha256()
    try:
        with open(a.log, 'rb') as f:
            report = read_events(digest.update(raw) or raw for raw in f)
    except OSError:
        raise Blocked('summarize', '日志读不出来') from None
    del report['ends'], report['progress']
    report['log_sha256'] = digest.hexdigest()
    print(json.dumps(report, ensure_ascii=False, indent=1))
    return 2 if report['invalid'] else 1 if report['failed'] else 0


def main():
    try:
        return command()
    except Blocked as stop:
        receipt = stop.receipt
    except Exception as error:  # 走到哪一步不明，不能报 1，也不带出原文
        receipt = {'status': 'invalid', 'executed': None, 'stage': 'unknown', 'reason': type(error).__name__}
    print(json.dumps(receipt, ensure_ascii=False))
    return 2


if __name__ == '__main__':
    sys.stdout.reconfigure(encoding='utf-8')
    sys.exit(main())
