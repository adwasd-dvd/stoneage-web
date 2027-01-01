#!/usr/bin/env python3
"""单个模拟任务号的离线只读取证（#2705）。

  python3 -I -B evidence.py 留存目录 --expect 登记.json

用固定摘要的 simlines 判读器重算留存的完整线日志，再与回执、摘要和登记值逐项核对。
只读文件，不写盘、不联网、不启动命令，不执行数据里的内容，也不签发。
输出只有固定代码、数字和登记值，不含原文、路径和自由文字。

退出码：0 证据齐且重算通过；1 重算确认用例失败；2 证据矛盾、日志无效或输入不合法；3 有缺件，待证。
0 也不等于签验：运行时声明由执行端写，本程序只能核它与登记摘要相同，不能证明内容属实。
"""
import sys
sys.dont_write_bytecode = True
import argparse, errno, hashlib, json, os, re, stat, types
from pathlib import Path

# 受信判读器：ai-game 42567d42 的 scripts/simlines/simlines.py。文件变了就拒绝，复核后再改这里。
JUDGE = Path(__file__).resolve().parents[1] / 'simlines/simlines.py'
JUDGE_SHA256 = '7bb574834ae2ed578bf1f4f1449f9cc14dff1607f18f5254777612010dd0a074'
ALLOWED = ('origins', 'trio-open')
ACTORS = ('PM', 'DEV-01', 'DEV-02', 'DEV-03', 'QA')
STATES = ('running', 'done', 'paused', 'stopped')
EMPTY = hashlib.sha256(b'').hexdigest()  # 各处一致也只说明都没有内容
SMALL, LOG, ROW, SECONDS = 1 << 20, 1 << 30, 1 << 20, 10 ** 9
HEX = {n: re.compile(f'[0-9a-f]{{{n}}}') for n in (16, 40, 64)}
MODE = re.compile(r'sim:([1-3]):([a-z,-]+)')
LINE = ('executed', 'stage', 'status', 'exit', 'pass', 'fail', 'skip', 'virtual_seconds', 'exp_rate', 'seed')
RUNTIME = ('id', 'sha', 'task_log_sha256', 'simlines_sha256', 'status_source', 'commit_checked')
# 判读器的说明里可能带日志里的名字，只按固定句式换成代码。
REASONS = [(re.compile(p), code) for p, code in (
    ('编译失败', 'build_failed'), (r'\d+ 行不是 JSON', 'log_not_json'), (r'\d+ 个事件不合法', 'event_illegal'),
    (r'\d+ 个包没有完整的开始和结束', 'package_unfinished'), (r'\d+ 个用例没有结束', 'case_unfinished'),
    (r'\d+ 个终态没有对应的开始', 'end_without_start'), (r'\d+ 个包或用例重复', 'duplicate_end_or_start'),
    (r'\d+ 个事件在包结束之后', 'event_after_package'), (r'\d+ 个用例事件不在开始和终态之间', 'event_outside_case'),
    ('没有包级结果', 'package_missing'), ('没有用例运行', 'case_missing'), (r'\d+ 个用例被跳过', 'case_skipped'),
    (r'Test\w+(?:/\d)? 没有通过或失败结果', 'case_missing'), (r'不在固定目录里的用例 .*', 'case_unexpected'),
    (r'Test\w+(?:/\d)? 缺少输出 .*', 'proof_missing'), (r'没有失败用例但退出码为 .*', 'exit_mismatch'),
    ('有失败用例但退出码为 0', 'exit_mismatch'))]


class Bad(Exception):
    """输入不可用。只带固定代码。"""


class Gone(Exception):
    """没有这份文件。"""


class Parser(argparse.ArgumentParser):
    def error(self, message):  # 原消息会带出请求原文
        raise Bad('arguments_invalid')


def same(a, b):
    return type(a) is type(b) and a == b  # True 不当 1


def hexed(value, size):
    return isinstance(value, str) and HEX[size].fullmatch(value) is not None


def unique(pairs):
    if len(dict(pairs)) != len(pairs):
        raise ValueError
    return dict(pairs)


def refuse(text):
    raise ValueError


def opened(where, name, limit):
    """按目录句柄逐级打开。任何一级是链接、不是普通文件或过大都拒绝。"""
    folder, held = where, []
    try:
        *parents, last = name.split('/')
        for part in parents:
            folder = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=folder)
            held.append(folder)
        fd = os.open(last, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=folder)
    except OSError as error:
        raise Gone if error.errno == errno.ENOENT else Bad('file_unreadable') from None
    finally:
        for x in held:
            os.close(x)
    info = os.fstat(fd)
    if not stat.S_ISREG(info.st_mode) or info.st_size > limit:
        os.close(fd)
        raise Bad('file_unreadable')
    return os.fdopen(fd, 'rb')


def rows(f, digest, limit):
    """逐行读并计摘要，判读与摘要用同一次读到的内容。读的过程中文件变了就作废。"""
    before, total = os.fstat(f.fileno()), 0
    while raw := f.readline(ROW + 1):
        total += len(raw)
        if len(raw) > ROW or total > limit:
            raise Bad('file_too_large')
        digest.update(raw)
        yield raw
    after = os.fstat(f.fileno())
    if (before.st_size, before.st_mtime_ns) != (after.st_size, after.st_mtime_ns) or total != after.st_size:
        raise Bad('file_changed')


def document(where, name):
    """读一份小 JSON 对象，返回内容和摘要。"""
    digest = hashlib.sha256()
    with opened(where, name, SMALL) as f:
        raw = b''.join(rows(f, digest, SMALL))
    try:
        got = json.loads(raw.decode('utf-8'), object_pairs_hook=unique, parse_constant=refuse)
    except (ValueError, RecursionError):
        raise Bad('json_invalid') from None
    if not isinstance(got, dict):
        raise Bad('json_invalid')
    return got, digest.hexdigest()


def trusted_judge():
    """只执行摘要相符的那一份字节，不走 import，免得核对之后文件被换。"""
    try:
        source = JUDGE.read_bytes()
    except OSError:
        raise Bad('judge_unreadable') from None
    if hashlib.sha256(source).hexdigest() != JUDGE_SHA256:
        raise Bad('judge_changed')
    module = types.ModuleType('trusted_simlines')
    module.__file__ = str(JUDGE)
    exec(compile(source, 'simlines.py', 'exec'), module.__dict__)
    return module


def expectation(path):
    """登记值由收件人照原单填写，不得放在留存目录里自证。"""
    try:
        where = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
    except OSError:
        raise Bad('expect_unreadable') from None
    try:
        want, _ = document(where, path.name)
    finally:
        os.close(where)
    need = {'id', 'sha', 'actor', 'mode', 'pr', 'task_log_sha256', 'program_sha256', 'line_log_sha256'}
    mode = MODE.fullmatch(want['mode']) if isinstance(want.get('mode'), str) else None
    names = mode[2].split(',') if mode else []
    logs = want.get('line_log_sha256')
    if (not need <= set(want) <= need | {'runtime_sha256'} or not names or len(set(names)) != len(names)
            or not set(names) <= set(ALLOWED) or int(mode[1]) > len(names)
            or not hexed(want['id'], 16) or not hexed(want['sha'], 40) or want['actor'] not in ACTORS
            or type(want['pr']) is not int or not 0 <= want['pr'] <= 999999
            or not isinstance(logs, dict) or set(logs) != set(names)
            or not all(hexed(x, 64) for x in (want['task_log_sha256'], want['program_sha256'], *logs.values()))
            or ('runtime_sha256' in want and not hexed(want['runtime_sha256'], 64))):
        raise Bad('expect_invalid')
    return want, int(mode[1]), names


def final_state(progress):
    """最后一条进度里的状态。判读器只认第一个 state=，这里相同。"""
    last = next((x for x in reversed(progress) if x.startswith(('STEP ', 'PETS '))), '')
    found = re.match(r'(?:(?! state=).)* state=(\S*)', last)
    return None if not found else found[1] if found[1] in STATES else 'other'


def receipt_digests(receipt, want, names):
    """回执自带的程序摘要、线名和逐线日志摘要。返回按线名取的各线、缺项和矛盾。"""
    late, wrong, rows_by = [], [], {}
    if 'program_sha256' not in receipt:
        late.append('receipt_program_missing')
    elif not same(receipt['program_sha256'], want['program_sha256']):
        wrong.append('receipt_program_mismatch')
    lines = receipt.get('lines')
    if 'lines' not in receipt:
        late.append('receipt_lines_missing')
    elif (not isinstance(lines, list) or not all(isinstance(x, dict) and isinstance(x.get('line'), str) for x in lines)
          or sorted(x['line'] for x in lines) != sorted(names)):  # 多、少、重复都不行，先后不论
        wrong.append('receipt_lines_mismatch')
    else:
        rows_by = {x['line']: x for x in lines}
        for name, row in rows_by.items():
            if 'log_sha256' not in row:
                late.append('receipt_field_missing')
            elif not same(row['log_sha256'], want['line_log_sha256'][name]):
                wrong.append('receipt_line_log_mismatch')
    return rows_by, late, wrong


def receipt_line(row, against):
    """回执里的一条线与重算逐项对；没有线日志时只能与摘要对。"""
    if row is None:  # 整份 lines 缺失，已另记
        return [], []
    return (['receipt_field_missing'] if any(k not in row for k in LINE) else [],
            ['receipt_line_mismatch'] if any(k in row and not same(row[k], against.get(k)) for k in LINE) else [])


def receipt_state(receipt, status):
    """回执总状态和退出码。明确矛盾、缺项、不认识的写法分开；失败和拒跑的回执没有实物，不猜格式。"""
    late = [] if {'status', 'exit'} <= set(receipt) else ['receipt_status_missing']
    said, code = receipt.get('status', ''), receipt.get('exit', 1)
    if status == 'passed':
        clash = 'status' in receipt and said != 'passed' or 'exit' in receipt and not same(code, 0)
    else:
        clash = not isinstance(said, str) or said == 'passed' or type(code) is not int or code == 0
        if status == 'failed' and not clash and not late and (said, code) != ('failed', 1):
            late.append('receipt_status_unknown')
    return late, ['receipt_status_mismatch'] if clash else []


def recompute(simlines, where, line, want, recorded, row):
    """重算一条线。摘要不符时不判读，免得别的日志看上去像通过。"""
    out = {'line': line, 'status': 'not_run', 'log_sha256': 'missing', 'virtual_seconds': None, 'groups': [], 'reasons': []}
    digest = hashlib.sha256()
    with opened(where, f'{line}/test.json', LOG) as f:
        report = simlines.read_events(rows(f, digest, LOG))
    if digest.hexdigest() != want:
        return {**out, 'status': 'invalid', 'log_sha256': 'mismatch', 'reasons': ['line_log_mismatch']}, [], []
    code = recorded.get('exit')
    if type(code) is not int:
        return {**out, 'status': 'invalid', 'log_sha256': 'recomputed', 'reasons': ['exit_missing']}, [], []
    groups, invalid, status = simlines.judge(line, report, code)
    reasons = {next((c for p, c in REASONS if p.fullmatch(x)), 'judge_other') for x in invalid}
    spec, clocks = simlines.LINES[line], [g['virtual_seconds'] for g in groups]
    if any(x is not None and x > SECONDS for x in clocks):
        return {**out, 'status': 'invalid', 'log_sha256': 'recomputed', 'reasons': ['seconds_out_of_range']}, [], []
    total = None if None in clocks else sum(clocks)
    shown = []
    for sub, g in zip(spec['subs'], groups):
        test = f"{spec['test']}/{sub}" if sub else spec['test']
        shown.append({'name': f'{simlines.PACKAGE}.{test}', 'result': g['result'], 'virtual_seconds': g['virtual_seconds'],
                      'final_state': final_state(report['progress'].get((simlines.PACKAGE, test), []))})
    out.update(status=status, log_sha256='recomputed', virtual_seconds=total, groups=shown, reasons=sorted(reasons))
    # 与运行时摘要逐项对，差一项或缺一项都不算数。明细按 simlines.run_line 的同一上限裁剪；内容只比较，不输出。
    against = {'executed': True, 'stage': 'done', 'status': status, 'pass': report['pass'], 'fail': report['fail'],
               'skip': report['skip'], 'exp_rate': spec['rate'], 'seed': spec['seed'], 'log_sha256': want,
               'failed': report['failed'][:5], 'skipped': report['skipped'][:5]}
    wrong = [] if all(same(recorded.get(k), v) for k, v in against.items()) else ['summary_line_mismatch']
    if not same(recorded.get('virtual_seconds', ''), total):
        wrong.append('summary_total_mismatch')
    listed = recorded.get('groups')
    if not (isinstance(listed, list) and len(listed) == len(groups)
            and all(isinstance(x, dict) and set(x) == set(g) and all(same(x[k], g[k]) for k in g) for x, g in zip(listed, groups))):
        wrong.append('summary_group_mismatch')
    if not isinstance(recorded.get('invalid'), list) or bool(recorded['invalid']) != (status == 'invalid'):
        wrong.append('summary_line_mismatch')
    late, clash = receipt_line(row, {**against, 'exit': code, 'virtual_seconds': total})
    return out, late, wrong + clash


def runtime_statement(where, want):
    """执行端对当时所用脚本的声明。与重算分开报，永远不会写成已核实。"""
    got = {'statement': 'missing', 'simlines': 'unknown', 'status_source': 'unknown', 'commit': 'unknown'}
    try:
        said, digest = document(where, 'runtime.json')
    except Gone:
        return got, ['runtime_missing'], []
    if 'runtime_sha256' not in want:  # 只有目录里自带的一份，来源没有另外登记，内容不采信
        return {**got, 'statement': 'unanchored'}, ['runtime_unanchored'], []
    if digest != want['runtime_sha256']:
        return {**got, 'statement': 'mismatch'}, [], ['runtime_mismatch']
    if (set(said) != set(RUNTIME) or any(not same(said[k], want[k]) for k in ('id', 'sha', 'task_log_sha256'))
            or not hexed(said['simlines_sha256'], 64) or type(said['commit_checked']) is not bool):
        return {**got, 'statement': 'mismatch'}, [], ['runtime_mismatch']
    got = {'statement': 'declared', 'simlines': 'declared_same_as_judge', 'status_source': 'declared_simlines_judge',
           'commit': 'declared_checked' if said['commit_checked'] else 'unknown'}
    wrong = []
    if said['simlines_sha256'] != JUDGE_SHA256:
        got['simlines'] = 'mismatch'
        wrong.append('runtime_script_mismatch')
    if said['status_source'] != 'simlines.judge':
        got['status_source'] = 'mismatch'
        wrong.append('runtime_source_mismatch')
    return got, [], wrong


def examine(folder, expect):
    want, slots, names = expectation(expect)
    out = {'tool': 'sim-evidence/1', 'scope': 'single_run', 'signed': False, 'verdict': None,
           'task': {k: want[k] for k in ('id', 'sha', 'actor', 'mode', 'pr')},
           'recompute': {'judge_sha256': JUDGE_SHA256, 'status': None, 'lines': []},
           'runtime': None, 'bindings': {'receipt': 'missing', 'summary': 'missing', 'task_log': 'missing', 'program': 'missing'},
           'pending': [], 'reasons': []}
    pending, reasons, bound = out['pending'], out['reasons'], out['bindings']
    simlines = trusted_judge()
    try:
        where = os.open(folder, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    except OSError:
        raise Bad('input_unreadable') from None
    try:
        if expect.resolve().is_relative_to(folder.resolve()):
            raise Bad('expect_inside_input')
        # 一、身份与摘要。任何一项矛盾就不再判读。
        receipt = summary = None
        said = {}
        try:
            receipt, _ = document(where, 'receipt.json')
            ok = all(same(receipt.get(k), want[k]) for k in ('id', 'sha', 'actor', 'mode', 'pr'))
            ok_log = same(receipt.get('log_sha256'), want['task_log_sha256'])
            reasons += [c for c, bad in (('receipt_identity_mismatch', not ok), ('receipt_log_mismatch', not ok_log)) if bad]
            said, late, wrong = receipt_digests(receipt, want, names)
            pending += late
            reasons += wrong
        except Gone:
            pending.append('receipt_missing')
        listed = {}
        try:
            summary, _ = document(where, 'summary.json')
            lines = summary.get('lines')
            shaped = isinstance(lines, list) and all(isinstance(x, dict) and isinstance(x.get('line'), str) for x in lines)
            listed = {x['line']: x for x in lines} if shaped else {}
            ok = (shaped and [x['line'] for x in lines] == names and same(summary.get('sha'), want['sha'])
                  and same(summary.get('slots_held'), slots) and type(summary.get('sha_verified')) is bool)
            ran = same(summary.get('executed'), True) and same(summary.get('stage'), 'run') and same(summary.get('build_exit'), 0)
            program = same(summary.get('program_sha256'), want['program_sha256'])
            logs = all(same(listed.get(n, {}).get('log_sha256'), want['line_log_sha256'][n]) for n in names)
            bound['summary'] = 'matched' if ok and ran and logs else 'mismatch'
            # 程序跑完即删，只能核记录，重算不了
            bound['program'] = 'mismatch' if not program else 'empty' if want['program_sha256'] == EMPTY else 'recorded_only'
            reasons += [c for c, bad in (('summary_identity_mismatch', not ok), ('summary_not_run', not ran),
                                         ('program_mismatch', not program), ('summary_log_mismatch', not logs)) if bad]
        except Gone:
            pending.append('summary_missing')
        try:
            digest = hashlib.sha256()
            with opened(where, 'task.log', LOG) as f:
                for _ in rows(f, digest, LOG):
                    pass
            bound['task_log'] = 'recomputed' if digest.hexdigest() == want['task_log_sha256'] else 'mismatch'
            reasons += ['task_log_mismatch'] if bound['task_log'] == 'mismatch' else []
            if bound['task_log'] == 'recomputed' and want['task_log_sha256'] == EMPTY:
                bound['task_log'] = 'empty'
                pending.append('task_log_empty')
        except Gone:
            pending.append('task_log_missing')
        if want['program_sha256'] == EMPTY:  # 空程序跑不出模拟，等于没有登记
            pending.append('program_empty')
        out['runtime'], late, wrong = runtime_statement(where, want)
        pending += late
        reasons += wrong
        if summary is not None and summary.get('sha_verified') is not True and out['runtime']['commit'] != 'declared_checked':
            pending.append('commit_source_missing')
        # 二、重算。
        judged = []
        if not reasons and receipt is not None and summary is not None:
            for line in names:
                try:
                    got, late, wrong = recompute(simlines, where, line, want['line_log_sha256'][line], listed[line], said.get(line))
                    judged.append(got['status'])
                    if got['status'] == 'invalid':
                        reasons.append('line_invalid')
                except Gone:
                    got = {'line': line, 'status': 'not_run', 'log_sha256': 'missing', 'virtual_seconds': None, 'groups': [], 'reasons': []}
                    pending.append('line_log_missing')
                    late, wrong = receipt_line(said.get(line), listed[line])
                pending += late
                reasons += wrong
                out['recompute']['lines'].append(got)
            status = summary.get('status')  # 缺线日志就没有重算结论，回执只能与摘要对
            if len(judged) == len(names):
                status = simlines.settle([{'executed': True, 'status': s} for s in judged])['status']
                out['recompute']['status'] = status
                if not same(summary.get('status'), status):
                    reasons.append('summary_status_mismatch')
            late, wrong = receipt_state(receipt, status)
            pending += late
            reasons += wrong
        if receipt is not None:
            bound['receipt'] = ('mismatch' if any(x.startswith('receipt_') for x in reasons)
                                else 'partial' if any(x.startswith('receipt_') for x in pending) else 'matched')
    finally:
        os.close(where)
    out['pending'], out['reasons'] = sorted(set(pending)), sorted(set(reasons))
    out['verdict'] = ('invalid' if reasons else 'failed' if 'failed' in judged else 'pending' if pending else 'evidence_complete')
    return out


def main(argv=None):
    p = Parser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument('folder', type=Path)
    p.add_argument('--expect', type=Path, required=True)
    try:
        a = p.parse_args(argv)
        out = examine(a.folder, a.expect)
    except Bad as stop:
        code = str(stop)
    except Gone:  # 只有登记文件会走到这里，留存目录里的缺件都已逐项记下
        code = 'expect_missing'
    except Exception:  # 不带出异常原文
        code = 'internal_error'
    else:
        code = None
    if code:
        out = {'tool': 'sim-evidence/1', 'scope': 'single_run', 'signed': False, 'verdict': 'invalid', 'pending': [], 'reasons': [code]}
    print(json.dumps(out, ensure_ascii=False, indent=1))
    return {'evidence_complete': 0, 'failed': 1, 'pending': 3}.get(out['verdict'], 2)


if __name__ == '__main__':
    sys.stdout.reconfigure(encoding='utf-8')
    sys.exit(main())
