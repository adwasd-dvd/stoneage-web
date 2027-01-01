"""单号取证的自测（#2705）。只用合成数据，不需要 Go，不联网，不碰共享锁。"""
import sys
sys.dont_write_bytecode = True
import contextlib, hashlib, io, json, os, re, subprocess, tempfile, unittest
from pathlib import Path
from unittest import mock

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import evidence, sample
from test_simlines import GOOD, events

SECRET = 'secret-/data/someone/私密'
DUO = ('origins', 'trio-open')
# 在工具运行前装审计钩子：写文件、改目录、起进程、联网一律当场中止。
GUARD = '''
import os, runpy, sys
BAN = ('socket.', 'subprocess.', 'os.system', 'os.exec', 'os.posix_spawn', 'os.fork', 'os.spawn', 'os.mkdir', 'os.rmdir', 'os.remove',
       'os.rename', 'os.link', 'os.symlink', 'os.truncate', 'os.chmod', 'os.chown', 'os.utime', 'shutil.', 'ctypes.', 'urllib.')
def hook(name, args):
    wrote = name == 'open' and ((isinstance(args[1], str) and set(args[1]) & set('wax+')) or
                                (isinstance(args[2], int) and args[2] & (os.O_WRONLY | os.O_RDWR | os.O_CREAT | os.O_TRUNC | os.O_APPEND)))
    if wrote or name.startswith(BAN):
        os.write(2, ('BANNED ' + name).encode())
        os._exit(99)
sys.addaudithook(hook)
if sys.argv[1] == 'probe':
    exec(sys.argv[2])
sys.argv = sys.argv[1:]
runpy.run_path(sys.argv[0], run_name='__main__')
'''


def ends(log, test, action):
    return next(n for n, x in enumerate(log) if x.get('Test') == test and x['Action'] == action)


def broken(kind, line):
    """PM 8107523481 列的四类反例，每条线各一份。"""
    spec, log = sample.simlines.LINES[line], events(line)
    sub = spec['subs'][1]
    test = f"{spec['test']}/{sub}"
    if kind == '截断':
        return sample.lines_of(log)[:-30]
    if kind == '重复终态':
        n = ends(log, test, 'pass')
        return sample.lines_of(log[:n + 1] + log[n:])
    if kind == '缺子':
        return sample.lines_of([x for x in log if x.get('Test') != test])
    return sample.lines_of(events(line, {sub: GOOD[line].replace('%d', sub).replace('state=running', 'state=paused')}))


class Base(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.kept, self.expect = self.root / 'case/kept', self.root / 'case/expect.json'

    def make(self, *args, **kw):
        sample.make(self.root / 'case', *args, **kw)

    def edit(self, name, change, reseal=False):
        path = self.expect if name == 'expect.json' else self.kept / name
        got = json.loads(path.read_text())
        change(got)
        sample.save(path, got)
        if reseal:  # 登记值随声明更新，只为测到声明内容本身
            self.edit('expect.json', lambda x: x.update(runtime_sha256=sample.sha(path.read_bytes())))

    def run_tool(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = evidence.main([str(self.kept), '--expect', str(self.expect)])
        self.assertNotIn('secret', out.getvalue())
        self.assertNotIn(str(self.root), out.getvalue())
        got = json.loads(out.getvalue())
        self.assertIs(got['signed'], False)
        return code, got

    def check(self, code, verdict, reasons=(), pending=()):
        exit_code, got = self.run_tool()
        self.assertEqual((exit_code, got['verdict'], got['reasons'], got['pending']), (code, verdict, sorted(reasons), sorted(pending)), got)
        return got


class Judged(Base):
    def test_two_good_lines(self):
        for line in DUO:
            with self.subTest(line=line):
                self.setUp()
                self.make((line,))
                got = self.check(0, 'evidence_complete')
                spec, row = sample.simlines.LINES[line], got['recompute']['lines'][0]
                self.assertEqual((row['status'], row['virtual_seconds'], row['log_sha256']), ('passed', 2700, 'recomputed'))
                self.assertEqual(row['groups'], [{'name': f"internal/world.{spec['test']}/{s}", 'result': 'pass', 'virtual_seconds': 900,
                                                  'final_state': 'running'} for s in spec['subs']])

    def test_both_lines_in_one_task(self):
        for slots in (1, 2):
            with self.subTest(slots=slots):
                self.setUp()
                self.make(DUO, slots=slots)
                got = self.check(0, 'evidence_complete')
                self.assertEqual([x['line'] for x in got['recompute']['lines']], list(DUO))

    def test_eight_bad_logs(self):
        # 日志从一开始就坏、摘要照实写无效；以及摘要谎报通过。两种都不能过。
        want = {'截断': 'log_not_json', '重复终态': 'duplicate_end_or_start', '缺子': 'case_missing', '末态暂停': 'proof_missing'}
        for line in DUO:
            for kind, code in want.items():
                for lie in (False, True):
                    with self.subTest(line=line, kind=kind, lie=lie):
                        self.setUp()
                        self.make((line,), {line: broken(kind, line)})
                        if lie:
                            self.edit('summary.json', lambda x: (x.update(status='passed'), x['lines'][0].update(status='passed', invalid=[])))
                            self.edit('receipt.json', lambda x: (x.update(status='passed', exit=0), x['lines'][0].update(status='passed')))
                        got = self.run_tool()
                        self.assertEqual((got[0], got[1]['verdict'], got[1]['recompute']['status']), (2, 'invalid', 'invalid'), got)
                        self.assertIn(code, got[1]['recompute']['lines'][0]['reasons'])
                        self.assertEqual({'summary_line_mismatch', 'summary_status_mismatch'} <= set(got[1]['reasons']), lie)
                        if kind == '末态暂停':
                            self.assertEqual(got[1]['recompute']['lines'][0]['groups'][1]['final_state'], 'paused')

    def test_real_failure_is_not_invalid(self):
        log = events('origins')
        log[ends(log, 'TestTrainingOrigins/2', 'pass')]['Action'] = 'fail'
        log[ends(log, 'TestTrainingOrigins', 'pass')]['Action'] = log[-1]['Action'] = 'fail'
        self.make(DUO, {'origins': sample.lines_of(log)}, {'origins': 1})
        got = self.check(1, 'failed')
        self.assertEqual([x['status'] for x in got['recompute']['lines']], ['failed', 'passed'])
        self.assertEqual([g['result'] for g in got['recompute']['lines'][0]['groups']], ['pass', 'fail', 'pass'])
        os.remove(self.kept / 'runtime.json')  # 缺件不能把失败冲淡成待证
        self.check(1, 'failed', pending=['runtime_missing', 'commit_source_missing'])

    def test_free_text_never_leaves(self):
        log = events('origins', {'0': GOOD['origins'].replace('detail=x', f'detail={SECRET} state=done ')
                                 .replace('state=running', f'state={SECRET}')})
        log[-1:-1] = [{'Action': a, 'Package': SECRET, **t} for a, t in (('start', {}), ('run', {'Test': SECRET}), ('skip', {'Test': SECRET}), ('pass', {}))]
        self.make(('origins',), {'origins': sample.lines_of(log)})
        code, got = self.run_tool()
        self.assertEqual((code, got['recompute']['lines'][0]['groups'][0]['final_state']), (2, 'other'))
        self.assertEqual(got['recompute']['lines'][0]['reasons'], ['case_skipped', 'case_unexpected', 'event_outside_case', 'proof_missing'])

    def test_every_judge_reason_has_a_code(self):
        # 判读器里每一句说明都要有对应代码，免得换版后悄悄落到 judge_other。
        text = evidence.JUDGE.read_text()
        body = text[text.index('def read_events'):text.index('def reap')]
        said = re.findall(r"\(\w+(?:\(\w+(?:\['\w+'\])?\))?, '([^']+)'\)", body) + re.findall(r"append\(f?['\"](.+?)['\"]\)", body)
        said = [x for x in said if x != 'headless']  # 内部状态，不是说明
        said += ['不在固定目录里的用例 p.t']
        fill = [('{count} {why}', '1 行不是 JSON'), ("{report['skip']}", '3'), ('{test}', 'TestTrioOpening/1'), ('{missing}', 'x'), ('{code}', '7')]
        self.assertGreater(len(said), 14)
        for x in said:
            for a, b in fill:
                x = x.replace(a, b)
            x = '2 ' + x if x[0] in '个行' else x
            with self.subTest(said=x):
                self.assertTrue(any(p.fullmatch(x) for p, _ in evidence.REASONS))


class Bound(Base):
    def test_wrong_head_role_id_or_digest(self):
        cases = [('receipt.json', {k: v}, ['receipt_identity_mismatch']) for k, v in
                 (('sha', 'b' * 40), ('id', '1' * 16), ('actor', 'PM'), ('pr', 7), ('pr', False), ('mode', 'sim:1:trio-open'))]
        cases += [('receipt.json', {'log_sha256': 'b' * 64}, ['receipt_log_mismatch']),
                  ('summary.json', {'sha': 'b' * 40}, ['summary_identity_mismatch']),
                  ('summary.json', {'slots_held': 2}, ['summary_identity_mismatch']),
                  ('summary.json', {'lines': []}, ['summary_identity_mismatch', 'summary_log_mismatch']),
                  ('summary.json', {'lines': SECRET}, ['summary_identity_mismatch', 'summary_log_mismatch']),
                  ('summary.json', {'program_sha256': 'b' * 64}, ['program_mismatch']),
                  ('summary.json', {'build_exit': 1}, ['summary_not_run'])]
        for name, change, reasons in cases:
            with self.subTest(name=name, change=change):
                self.setUp()
                self.make()
                self.edit(name, lambda x: x.update(change))
                got = self.check(2, 'invalid', reasons)
                self.assertEqual((got['recompute']['status'], got['recompute']['lines']), (None, []))  # 身份不对就不给出判读

    def test_swapped_log_is_not_shown(self):
        # 换成另一份同样能通过的日志：不得显示它的结果。
        self.make()
        path = self.kept / 'origins/test.json'
        path.write_bytes(path.read_bytes().replace(b's=900', b's=901'))
        got = self.check(2, 'invalid', ['line_invalid', 'summary_status_mismatch', 'receipt_status_mismatch'])
        self.assertEqual(got['recompute']['lines'][0]['reasons'], ['line_log_mismatch'])
        self.assertEqual((got['recompute']['lines'][0]['log_sha256'], got['recompute']['lines'][0]['groups']), ('mismatch', []))

    def test_task_log_is_recomputed(self):
        self.make()
        (self.kept / 'task.log').write_bytes(b'other')
        self.check(2, 'invalid', ['task_log_mismatch'])

    def test_totals_groups_and_status_must_match(self):
        def line(**kw):
            return lambda x: x['lines'][0].update(kw)

        def group(**kw):
            return lambda x: x['lines'][0]['groups'][1].update(kw)
        cases = [(line(virtual_seconds=2701), ['summary_total_mismatch']), (line(virtual_seconds=2700.0), ['summary_total_mismatch']),
                 (group(virtual_seconds=901), ['summary_group_mismatch']), (group(result='fail'), ['summary_group_mismatch']),
                 (group(group='3'), ['summary_group_mismatch']), (line(groups=[]), ['summary_group_mismatch']),
                 (line(skip=1), ['summary_line_mismatch']), (line(exp_rate=300), ['summary_line_mismatch']),
                 (line(seed='1'), ['summary_line_mismatch']), (line(executed=1), ['summary_line_mismatch']),
                 (line(stage='run'), ['summary_line_mismatch']), (line(status='failed'), ['summary_line_mismatch']),
                 (line(invalid=[SECRET]), ['summary_line_mismatch']),
                 (line(exit=1), ['line_invalid', 'summary_line_mismatch', 'summary_status_mismatch', 'receipt_status_mismatch']),
                 (lambda x: x.update(status='failed'), ['summary_status_mismatch'])]
        for n, (change, reasons) in enumerate(cases):
            with self.subTest(n=n):
                self.setUp()
                self.make()
                self.edit('summary.json', change)
                if 'line_invalid' in reasons:  # 回执的线照实写无效，矛盾仍只在摘要和回执总状态上
                    self.edit('receipt.json', lambda x: x['lines'][0].update(status='invalid', exit=1))
                self.check(2, 'invalid', reasons)
        for code in (None, False, '0'):  # 退出码缺失或类型不对时不能当 0
            with self.subTest(exit=code):
                self.setUp()
                self.make()
                self.edit('summary.json', line(exit=code))
                got = self.check(2, 'invalid', ['line_invalid', 'summary_status_mismatch', 'receipt_status_mismatch'])
                self.assertEqual(got['recompute']['lines'][0]['reasons'], ['exit_missing'])
        for change in ({'status': 'failed'}, {'exit': 1}, {'exit': False}):
            with self.subTest(change=change):
                self.setUp()
                self.make()
                self.edit('receipt.json', lambda x: x.update(change))
                self.check(2, 'invalid', ['receipt_status_mismatch'])


def failing(line, sub):
    """一份完整的失败日志：子用例、父用例和包都失败。"""
    spec, log = sample.simlines.LINES[line], events(line)
    log[ends(log, f"{spec['test']}/{sub}", 'pass')]['Action'] = 'fail'
    log[ends(log, spec['test'], 'pass')]['Action'] = log[-1]['Action'] = 'fail'
    return sample.lines_of(log)


class Receipt(Base):
    """回执自己带的程序摘要、逐线数据和总状态（#2761 独审 6518297073）。登记、摘要、日志和声明都不动。"""

    def row(self, n=0, **kw):
        self.edit('receipt.json', lambda x: x['lines'][n].update(kw))

    def refused(self, reasons, shown, pending=()):
        got = self.check(2, 'invalid', reasons, pending)
        self.assertEqual(got['bindings']['receipt'], 'mismatch')
        self.assertEqual(got['recompute']['status'] is not None, shown)
        self.assertEqual(got['recompute']['lines'] != [], shown)
        return got

    def test_digests_and_names(self):
        # 身份或摘要不符：不给出判读。
        task = 'log_sha256'
        cases = [(lambda x: x.update(program_sha256='f' * 64), 'receipt_program_mismatch'), (lambda x: x.update(program_sha256=None), 'receipt_program_mismatch'),
                 (lambda x: x['lines'][0].update(log_sha256=x[task]), 'receipt_line_log_mismatch'),
                 (lambda x: x['lines'][0].update(log_sha256=None), 'receipt_line_log_mismatch'),
                 (lambda x: x.update(log_sha256=x['lines'][0][task]), 'receipt_log_mismatch'),
                 (lambda x: x['lines'][0].update(line='trio-open'), 'receipt_lines_mismatch'), (lambda x: x['lines'][0].pop('line'), 'receipt_lines_mismatch'),
                 (lambda x: x['lines'].append(x['lines'][0]), 'receipt_lines_mismatch'), (lambda x: x['lines'].clear(), 'receipt_lines_mismatch'),
                 (lambda x: x.update(lines={'origins': {}}), 'receipt_lines_mismatch'), (lambda x: x.update(lines=[SECRET]), 'receipt_lines_mismatch'),
                 (lambda x: x['lines'][0].update(line=[SECRET]), 'receipt_lines_mismatch')]
        for n, (change, reason) in enumerate(cases):
            with self.subTest(n=n, reason=reason):
                self.setUp()
                self.make()
                self.edit('receipt.json', change)
                self.refused([reason], False)

    def test_every_line_value_is_compared(self):
        for change in ({'status': 'failed'}, {'status': SECRET}, {'executed': False}, {'executed': 1}, {'stage': 'run'}, {'exit': 1}, {'exit': False},
                       {'pass': 3}, {'pass': 4.0}, {'fail': 1}, {'fail': False}, {'skip': 1}, {'skip': '0'}, {'exp_rate': 300}, {'seed': '2519'},
                       {'seed': [2519, 2520]}, {'virtual_seconds': 2701}, {'virtual_seconds': 2700.0}, {'virtual_seconds': None}):
            with self.subTest(change=change):
                self.setUp()
                self.make()
                self.row(**change)
                self.refused(['receipt_line_mismatch'], True)

    def test_missing_values_are_not_complete(self):
        fields = [x for x in sample.RECEIPT_LINE if x != 'line']
        cases = [(lambda x: x.pop('program_sha256'), 'receipt_program_missing'), (lambda x: x.pop('lines'), 'receipt_lines_missing'),
                 (lambda x: x.pop('status'), 'receipt_status_missing'), (lambda x: x.pop('exit'), 'receipt_status_missing')]
        cases += [(lambda x, k=k: x['lines'][0].pop(k), 'receipt_field_missing') for k in fields]
        for n, (change, pending) in enumerate(cases):
            with self.subTest(n=n, pending=pending):
                self.setUp()
                self.make()
                self.edit('receipt.json', change)
                got = self.check(3, 'pending', pending=[pending])
                self.assertEqual((got['bindings']['receipt'], got['recompute']['status']), ('partial', 'passed'))

    def test_missing_value_does_not_hide_a_contradiction(self):
        self.make()
        self.edit('receipt.json', lambda x: (x['lines'][0].pop('seed'), x['lines'][0].update(skip=1), x.pop('status'), x.update(exit=1)))
        self.refused(['receipt_line_mismatch', 'receipt_status_mismatch'], True, ['receipt_field_missing', 'receipt_status_missing'])

    def test_failed_status_and_exit(self):
        # 重算确认失败时，只有 failed 加退出 1 相符。明说通过或退出 0 是矛盾；其他写法没有实物，记未知，失败结论保留。
        lie, unknown, lost, both = ('invalid', ['receipt_status_mismatch'], []), ('failed', [], ['receipt_status_unknown']), ('failed', [], ['receipt_status_missing']), \
            ('invalid', ['receipt_status_mismatch'], ['receipt_status_missing'])
        for status, code, (verdict, reasons, pending) in (
                ('failed', 1, ('failed', [], [])), ('passed', 1, lie), ('failed', 0, lie), ('passed', 0, lie), ('refused', 0, lie), ('failed', False, lie),
                ('failed', '1', lie), (None, 1, lie), ('failed', 2, unknown), ('failed', 137, unknown), ('refused', 1, unknown), (SECRET, 2, unknown),
                ('', 1, lost), ('passed', '', both), ('failed', '', lost), ('', 0, both)):
            with self.subTest(status=status, code=code):
                self.setUp()
                self.make(('origins',), {'origins': failing('origins', 2)}, {'origins': 1})
                self.edit('receipt.json', lambda x: x.update(status=status, exit=code))
                self.edit('receipt.json', lambda x: [x.pop(k) for k in ('status', 'exit') if x[k] == ''])  # 空串代表没有这个字段
                got = self.check(2 if verdict == 'invalid' else 1, verdict, reasons, pending)
                self.assertEqual(got['recompute']['status'], 'failed')  # 实际失败照样显示
                self.assertEqual(got['bindings']['receipt'], 'mismatch' if reasons else 'partial' if pending else 'matched')

    def test_passed_run_accepts_nothing_else(self):
        for change in ({'status': 'refused'}, {'exit': 2}, {'status': 'failed', 'exit': 1}, {'status': None}, {'exit': None}):
            with self.subTest(change=change):
                self.setUp()
                self.make()
                self.edit('receipt.json', lambda x: x.update(change))
                self.refused(['receipt_status_mismatch'], True)

    def test_refused_run_is_never_a_failed_case(self):
        # 拒跑没有线日志。没有摘要是待证，摘要写明没跑是矛盾，都不能变成用例失败。
        self.make()
        os.remove(self.kept / 'origins/test.json')
        self.edit('receipt.json', lambda x: (x.update(status='refused', exit=2), x.pop('lines')))
        summary = (self.kept / 'summary.json').read_bytes()
        os.remove(self.kept / 'summary.json')
        self.check(3, 'pending', pending=['receipt_lines_missing', 'summary_missing'])
        (self.kept / 'summary.json').write_bytes(summary)
        self.edit('summary.json', lambda x: x.update(status='blocked', executed=False, stage='build'))
        self.check(2, 'invalid', ['summary_not_run'], ['receipt_lines_missing'])

    def test_contradiction_survives_a_missing_line_log(self):
        # 没有线日志就重算不了，但回执和摘要对不上仍是矛盾。
        for change, reason in ((lambda x: x['lines'][0].update(virtual_seconds=2701), 'receipt_line_mismatch'),
                               (lambda x: x.update(status='failed', exit=1), 'receipt_status_mismatch')):
            with self.subTest(reason=reason):
                self.setUp()
                self.make()
                os.remove(self.kept / 'origins/test.json')
                self.edit('receipt.json', change)
                got = self.check(2, 'invalid', [reason], ['line_log_missing'])
                self.assertIsNone(got['recompute']['status'])
        self.setUp()  # 对照：各处一致写失败、只缺线日志，是待证，不报矛盾
        self.make(('origins',), {'origins': failing('origins', 2)}, {'origins': 1})
        os.remove(self.kept / 'origins/test.json')
        self.check(3, 'pending', pending=['line_log_missing'])


class Summary(Base):
    """当时摘要里的末行、失败和跳过明细（#2761 跟审 6518491066）。回执、日志、登记和声明都不动。"""

    def each(self, change, logs=None, codes=None, names=None):
        """每条线的每一组各改一次，单线和双线都走到。返回各次的退出码和原因。"""
        got = []
        for lines in names or (('origins',), ('trio-open',), DUO):
            for n in range(len(lines)):
                for g in range(3):
                    with self.subTest(lines=lines, n=n, group=g):
                        self.setUp()
                        self.make(lines, logs, codes, len(lines))
                        self.edit('summary.json', lambda x: change(x['lines'][n], x['lines'][n]['groups'][g]))
                        code, out = self.run_tool()
                        self.assertEqual(out['recompute']['lines'][n]['groups'][g]['name'].rsplit('/')[-1], str(sample.simlines.LINES[lines[n]]['subs'][g]))
                        got.append((code, out['reasons']))
        return got

    def test_last_row_must_match(self):
        changes = [lambda _, g: g.update(last=g['last'].replace('state=running', 'state=paused')), lambda _, g: g.update(last=g['last'].replace(' s=900 ', ' s=901 ')),
                   lambda _, g: g.pop('last'), lambda _, g: g.update(last=None), lambda _, g: g.update(last=[g['last']]), lambda _, g: g.update(last=''),
                   lambda _, g: g.update(last=g['last'] + ' '), lambda _, g: g.update(last=SECRET), lambda _, g: g.update(note=SECRET)]
        for change in changes:
            self.assertEqual(set(map(str, self.each(change))), {"(2, ['summary_group_mismatch'])"})
        self.assertEqual(set(map(str, self.each(lambda *_: None))), {'(0, [])'})  # 对照

    def test_failed_and_skipped_must_match(self):
        def case(x):
            return f"{sample.simlines.LINES[x['line']]['test']}/0"
        changes = [lambda x, _: x.update(failed=['internal/world.' + case(x)]), lambda x, _: x.update(skipped=[{'package': 'internal/world', 'test': case(x), 'reason': SECRET, 'at': None}])]
        changes += [lambda x, _, k=k, v=v: x.update({k: v}) for k in ('failed', 'skipped') for v in (None, {}, '', 0, False, [None])]
        changes += [lambda x, _, k=k: x.pop(k) for k in ('failed', 'skipped')]
        for change in changes:
            self.assertEqual(set(map(str, self.each(change))), {"(2, ['summary_line_mismatch'])"})

    def test_failed_group_without_progress(self):
        # 真正失败的组可以一行进度都没有，判读器给 null。照写就相符，换成别的或缺项不行。
        log = [x for x in map(json.loads, failing('origins', 2).splitlines()) if not (x.get('Test') == 'TestTrainingOrigins/2' and x['Action'] == 'output')]
        logs, codes = {'origins': sample.lines_of(log)}, {'origins': 1}

        def start():
            self.setUp()
            self.make(('origins',), logs, codes)
        start()
        line = json.loads((self.kept / 'summary.json').read_text())['lines'][0]
        self.assertEqual((line['groups'][1]['last'], line['groups'][1]['virtual_seconds'], line['virtual_seconds']), (None, None, None))
        self.assertEqual(line['failed'], ['internal/world.TestTrainingOrigins', 'internal/world.TestTrainingOrigins/2'])
        self.check(1, 'failed')
        for change, reason in ((lambda x: x['groups'][1].update(last='STEP s=900 state=running'), 'summary_group_mismatch'), (lambda x: x['groups'][1].update(last=''), 'summary_group_mismatch'),
                               (lambda x: x['groups'][1].pop('last'), 'summary_group_mismatch'), (lambda x: x['groups'][1].pop('virtual_seconds'), 'summary_group_mismatch'),
                               (lambda x: x['groups'][0].update(last=None), 'summary_group_mismatch'), (lambda x: x.pop('virtual_seconds'), 'summary_total_mismatch'),
                               (lambda x: x.update(failed=[]), 'summary_line_mismatch'), (lambda x: x['failed'].pop(), 'summary_line_mismatch'),
                               (lambda x: x['failed'].reverse(), 'summary_line_mismatch'), (lambda x: x['failed'].append(SECRET), 'summary_line_mismatch')):
            with self.subTest(reason=reason):
                start()
                self.edit('summary.json', lambda x: change(x['lines'][0]))
                self.assertEqual(self.check(2, 'invalid', [reason])['recompute']['status'], 'failed')

    def test_same_cut_as_the_judge(self):
        # 末行只留前 200 字，失败和跳过各留前 5 条。
        long = GOOD['origins'].replace('detail=x', 'detail=' + '长' * 300)
        self.make(('origins',), {'origins': sample.lines_of(events('origins', {'0': long}))})
        self.check(0, 'evidence_complete')
        full = long.splitlines()[-1]
        self.assertEqual(json.loads((self.kept / 'summary.json').read_text())['lines'][0]['groups'][0]['last'], full[:200])
        for last in (full, full[:201], full[:199], full[:199] + '短'):
            self.edit('summary.json', lambda x: x['lines'][0]['groups'][0].update(last=last))
            self.check(2, 'invalid', ['summary_group_mismatch'])
        for action, key in (('fail', 'failed'), ('skip', 'skipped')):  # 多出的用例本来就无效，这里只看明细对不对得上
            with self.subTest(key=key):
                self.setUp()
                log = events('origins')
                log[-1:-1] = [{'Action': a, 'Package': 'internal/world', 'Test': f'TestMore{n}'} for n in range(7) for a in ('run', action)]
                self.make(('origins',), {'origins': sample.lines_of(log)}, {'origins': 1})
                self.assertEqual(len(json.loads((self.kept / 'summary.json').read_text())['lines'][0][key]), 5)
                self.check(2, 'invalid', ['line_invalid'])
                self.edit('summary.json', lambda x: x['lines'][0][key].append(x['lines'][0][key][0]))
                self.check(2, 'invalid', ['line_invalid', 'summary_line_mismatch'])

    def test_no_field_can_change_unnoticed(self):
        # 摘要里每一个值逐个删掉、换类型、换值，都不能再报齐，免得以后又漏一项。
        def places(x, at=()):
            for k, v in x.items() if isinstance(x, dict) else enumerate(x) if isinstance(x, list) else ():
                yield (*at, k)
                yield from places(v, (*at, k))
        self.make(DUO, slots=2)
        clean = json.loads((self.kept / 'summary.json').read_text())
        every = list(places(clean))
        self.assertGreater(len(every), 60)
        for at in every:
            for how in ('删', '类型', '值'):
                with self.subTest(at=at, how=how):
                    got = json.loads(json.dumps(clean))
                    x = got
                    for k in at[:-1]:
                        x = x[k]
                    old = x[at[-1]]
                    if how == '删':
                        del x[at[-1]]
                    else:
                        x[at[-1]] = [old] if how == '类型' else not old if type(old) is bool else old + 1 if type(old) is int else old + 'x' if type(old) is str else None
                    sample.save(self.kept / 'summary.json', got)
                    code = self.run_tool()[0]
                    # 提交是否由脚本自己核过，摘要写 true 或 false 都合法，另由声明补足。
                    self.assertEqual(code == 0, at == ('sha_verified',) and how == '值')


class Crossed(Base):
    """双线：两条线的种子、秒数和摘要都不同，任何一项拿错线都要报。"""

    def two(self, fail=None):
        logs = {'trio-open': sample.lines_of(events('trio-open', {'1': GOOD['trio-open'].replace('%d', '1').replace('s=900', 's=901')}))}
        if fail:
            logs[fail] = failing(fail, 2)
        self.make(DUO, logs, {fail: 1} if fail else {})

    def swap(self, name, *keys):
        def change(x):
            a, b = x['lines']
            for k in keys:
                a[k], b[k] = b[k], a[k]
        self.edit(name, change)

    def test_control(self):
        self.two()
        got = self.check(0, 'evidence_complete')
        self.assertEqual([x['virtual_seconds'] for x in got['recompute']['lines']], [2700, 2701])
        self.edit('receipt.json', lambda x: x['lines'].reverse())  # 双线回执的先后没有实物，只按线名对
        self.check(0, 'evidence_complete')

    def test_receipt_values_from_the_other_line(self):
        for keys, reason in ((('seed',), 'receipt_line_mismatch'), (('virtual_seconds',), 'receipt_line_mismatch'),
                             (('log_sha256',), 'receipt_line_log_mismatch'), (('line',), 'receipt_line_log_mismatch')):
            with self.subTest(keys=keys):
                self.setUp()
                self.two()
                self.swap('receipt.json', *keys)
                self.check(2, 'invalid', [reason])

    def test_each_line_is_compared(self):
        for n in (0, 1):
            for change, reason in (({'skip': 1}, 'receipt_line_mismatch'), ({'log_sha256': 'f' * 64}, 'receipt_line_log_mismatch')):
                with self.subTest(n=n, change=change):
                    self.setUp()
                    self.two()
                    self.edit('receipt.json', lambda x: x['lines'][n].update(change))
                    self.check(2, 'invalid', [reason])

    def test_line_sets(self):
        for change in (lambda x: x['lines'].pop(), lambda x: x['lines'].pop(0), lambda x: x['lines'].append(x['lines'][0]),
                       lambda x: x['lines'].__setitem__(1, x['lines'][0]), lambda x: x['lines'][1].update(line='career')):
            self.setUp()
            self.two()
            self.edit('receipt.json', change)
            self.check(2, 'invalid', ['receipt_lines_mismatch'])

    def test_failure_on_the_wrong_line(self):
        for fail in DUO:
            with self.subTest(fail=fail):
                self.setUp()
                self.two(fail)
                got = self.check(1, 'failed')
                self.assertEqual([x['status'] for x in got['recompute']['lines']], ['failed' if x == fail else 'passed' for x in DUO])
                self.swap('receipt.json', 'status', 'exit', 'pass', 'fail')
                got = self.check(2, 'invalid', ['receipt_line_mismatch'])
                self.assertEqual([x['status'] for x in got['recompute']['lines']], ['failed' if x == fail else 'passed' for x in DUO])

    def test_swapped_files_summary_and_registration(self):
        self.two()
        a, b = (self.kept / x / 'test.json' for x in DUO)
        first, second = a.read_bytes(), b.read_bytes()
        a.write_bytes(second)
        b.write_bytes(first)
        got = self.check(2, 'invalid', ['line_invalid', 'summary_status_mismatch', 'receipt_status_mismatch'])
        self.assertEqual([(x['log_sha256'], x['groups']) for x in got['recompute']['lines']], [('mismatch', [])] * 2)
        self.setUp()
        self.two()
        self.swap('summary.json', 'log_sha256')
        self.check(2, 'invalid', ['summary_log_mismatch'])
        self.setUp()
        self.two()

        def cross(x):
            logs = x['line_log_sha256']
            logs['origins'], logs['trio-open'] = logs['trio-open'], logs['origins']
        self.edit('expect.json', cross)
        self.check(2, 'invalid', ['summary_log_mismatch', 'receipt_line_log_mismatch'])


class Missing(Base):
    def test_missing_files_are_pending(self):
        for name, pending in (('receipt.json', ['receipt_missing']), ('summary.json', ['summary_missing']), ('task.log', ['task_log_missing']),
                              ('origins/test.json', ['line_log_missing']), ('runtime.json', ['runtime_missing', 'commit_source_missing'])):
            with self.subTest(name=name):
                self.setUp()
                self.make()
                os.remove(self.kept / name)
                got = self.check(3, 'pending', pending=pending)
                judged = name in ('task.log', 'runtime.json')
                self.assertEqual(got['recompute']['status'], 'passed' if judged else None)

    def test_one_of_two_logs_missing(self):
        self.make(DUO)
        os.remove(self.kept / 'trio-open/test.json')
        got = self.check(3, 'pending', pending=['line_log_missing'])
        self.assertEqual([x['status'] for x in got['recompute']['lines']], ['passed', 'not_run'])
        self.assertIsNone(got['recompute']['status'])

    def test_empty_folder(self):
        self.make()
        for x in sorted(self.kept.rglob('*'), reverse=True):
            x.rmdir() if x.is_dir() else x.unlink()
        self.check(3, 'pending', pending=['receipt_missing', 'summary_missing', 'task_log_missing', 'runtime_missing'])

    def test_contradiction_outranks_missing(self):
        self.make()
        os.remove(self.kept / 'task.log')
        self.edit('receipt.json', lambda x: x.update(sha='b' * 40))
        self.check(2, 'invalid', ['receipt_identity_mismatch'], ['task_log_missing'])


class Runtime(Base):
    def test_folder_cannot_vouch_for_itself(self):
        # 目录里有声明，但登记里没有它的摘要：内容不采信，不拿仓内版本顶替。
        self.make()
        self.edit('expect.json', lambda x: x.pop('runtime_sha256'))
        got = self.check(3, 'pending', pending=['runtime_unanchored', 'commit_source_missing'])
        self.assertEqual(got['runtime'], {'statement': 'unanchored', 'simlines': 'unknown', 'status_source': 'unknown', 'commit': 'unknown'})
        self.assertEqual(got['recompute']['status'], 'passed')

    def test_recompute_alone_says_nothing_about_runtime(self):
        self.make()
        os.remove(self.kept / 'runtime.json')
        got = self.run_tool()[1]
        self.assertEqual((got['recompute']['judge_sha256'], got['runtime']['simlines']), (evidence.JUDGE_SHA256, 'unknown'))

    def test_statement_contents(self):
        for change, reasons in (({'simlines_sha256': 'b' * 64}, ['runtime_script_mismatch']), ({'status_source': SECRET}, ['runtime_source_mismatch']),
                                ({'id': '1' * 16}, ['runtime_mismatch']), ({'sha': 'b' * 40}, ['runtime_mismatch']),
                                ({'task_log_sha256': 'b' * 64}, ['runtime_mismatch']), ({'commit_checked': 1}, ['runtime_mismatch']),
                                ({'note': SECRET}, ['runtime_mismatch'])):
            with self.subTest(change=change):
                self.setUp()
                self.make()
                self.edit('runtime.json', lambda x: x.update(change), reseal=True)
                # 声明不作数时，提交来源也跟着缺证。
                self.check(2, 'invalid', reasons, ['commit_source_missing'] if reasons == ['runtime_mismatch'] else [])
        self.setUp()
        self.make()
        self.edit('runtime.json', lambda x: x.update(commit_checked=True, status_source='simlines.judge ', id=x['id']))
        self.check(2, 'invalid', ['runtime_mismatch'], ['commit_source_missing'])

    def test_commit_source(self):
        self.make()
        self.edit('runtime.json', lambda x: x.update(commit_checked=False), reseal=True)
        self.check(3, 'pending', pending=['commit_source_missing'])
        self.edit('summary.json', lambda x: x.update(sha_verified=True))
        self.check(0, 'evidence_complete')


class Hostile(Base):
    def test_links_folders_pipes_and_bad_json(self):
        outside = self.root / 'outside'
        outside.write_text('{}')

        def link(path):
            path.unlink()
            path.symlink_to(outside)

        def folder(path):
            path.unlink()
            path.mkdir()

        def pipe(path):
            path.unlink()
            os.mkfifo(path)
        for change in (link, folder, pipe):
            for name in ('receipt.json', 'summary.json', 'runtime.json', 'task.log', 'origins/test.json'):
                with self.subTest(change=change.__name__, name=name):
                    self.setUp()
                    outside = self.root / 'outside'
                    outside.write_text('{}')
                    self.make()
                    change(self.kept / name)
                    self.check(2, 'invalid', ['file_unreadable'])
        for text in ('', '[]', '{"id":1,"id":2}', '{"x":NaN}', '[' * 99999, f'{{"{SECRET}"'):
            with self.subTest(text=text[:20]):
                self.setUp()
                self.make()
                (self.kept / 'receipt.json').write_text(text)
                self.check(2, 'invalid', ['json_invalid'])

    def test_linked_line_folder(self):
        self.make()
        (self.kept / 'origins').rename(self.root / 'elsewhere')
        (self.kept / 'origins').symlink_to(self.root / 'elsewhere')
        self.check(2, 'invalid', ['file_unreadable'])

    def test_too_large(self):
        for name, limit in (('SMALL', 10), ('LOG', 10), ('ROW', 10)):
            with self.subTest(name=name):
                self.setUp()
                self.make()
                with mock.patch.object(evidence, name, limit):
                    code, got = self.run_tool()
                self.assertEqual((code, got['verdict']), (2, 'invalid'))
                self.assertIn(got['reasons'][0], ('file_unreadable', 'file_too_large'))
        self.setUp()
        self.make(('origins',), {'origins': sample.lines_of(events('origins', {'0': GOOD['origins'].replace('s=900', 's=1000000001')}))})
        self.assertIn('seconds_out_of_range', self.run_tool()[1]['recompute']['lines'][0]['reasons'])

    def test_file_that_changes_while_read(self):
        path = self.root / 'x'
        path.write_bytes(b'a\nb\n')
        with path.open('rb') as f:
            got = evidence.rows(f, hashlib.sha256(), 99)
            next(got)
            path.open('ab').write(b'c\n')
            with self.assertRaisesRegex(evidence.Bad, 'file_changed'):
                list(got)

    def test_expectation(self):
        for change in ({'id': 'x'}, {'sha': 'A' * 40}, {'sha': 'a' * 7}, {'actor': SECRET}, {'pr': True}, {'pr': -1}, {'task_log_sha256': None},
                       {'line_log_sha256': {}}, {'line_log_sha256': {'trio-open': 'b' * 64}}, {'runtime_sha256': ''}, {'more': SECRET},
                       {'mode': 'sim:1:career'}, {'mode': 'sim:1:career', 'line_log_sha256': {'career': 'b' * 64}},
                       {'mode': 'sim:2:origins'}, {'mode': 'sim:1:origins,origins'}, {'mode': 'full'}, {'mode': 1}):
            with self.subTest(change=change):
                self.setUp()
                self.make()
                self.edit('expect.json', lambda x: x.update(change))
                self.check(2, 'invalid', ['expect_invalid'])
        self.setUp()
        self.make()
        self.expect = self.expect.rename(self.kept / 'expect.json')
        self.check(2, 'invalid', ['expect_inside_input'])
        self.expect = self.root / 'none.json'
        self.check(2, 'invalid', ['expect_missing'])
        self.expect = self.root / 'none/none.json'
        self.check(2, 'invalid', ['expect_unreadable'])

    def test_changed_judge_is_refused(self):
        self.make()
        other = self.root / 'simlines.py'
        other.write_text(evidence.JUDGE.read_text() + '\nraise SystemExit(0)\n')
        with mock.patch.object(evidence, 'JUDGE', other):
            self.check(2, 'invalid', ['judge_changed'])

    def test_arguments_are_not_echoed(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
            self.assertEqual(evidence.main([SECRET, '--nope', SECRET]), 2)
        self.assertNotIn('secret', out.getvalue())

    def test_reads_only(self):
        self.make(DUO)
        run = lambda *a: subprocess.run((sys.executable, '-I', '-c', GUARD, *a), capture_output=True, text=True)
        for bad in ("open('x','w')", "import subprocess; subprocess.run(['true'])", "import socket; socket.create_connection(('127.0.0.1', 9))", "os.mkdir('x')"):
            self.assertEqual(run('probe', bad).returncode, 99)  # 先证明钩子拦得住
        before = {p: (p.stat().st_mtime_ns, p.is_file() and p.read_bytes()) for p in self.root.rglob('*')}
        got = run(str(HERE / 'evidence.py'), str(self.kept), '--expect', str(self.expect))
        self.assertEqual((got.returncode, got.stderr), (0, ''), got.stdout)
        self.assertEqual(before, {p: (p.stat().st_mtime_ns, p.is_file() and p.read_bytes()) for p in self.root.rglob('*')})


class Empty(Base):
    """PM 8109992317：各处摘要一致，但都是空内容的摘要。没有实物，不能报齐。"""

    def blank(self, log=False, program=False):
        void = sample.sha(b'')
        if log:
            (self.kept / 'task.log').write_bytes(b'')
            self.edit('receipt.json', lambda x: x.update(log_sha256=void))
            self.edit('expect.json', lambda x: x.update(task_log_sha256=void))
            self.edit('runtime.json', lambda x: x.update(task_log_sha256=void), reseal=True)
        if program:
            for name in ('receipt.json', 'summary.json', 'expect.json'):
                self.edit(name, lambda x: x.update(program_sha256=void))

    CASES = (({'log': True}, ['task_log_empty']), ({'program': True}, ['program_empty']),
             ({'log': True, 'program': True}, ['program_empty', 'task_log_empty']))

    def test_matching_empty_digests_are_pending(self):
        for names in (('origins',), DUO):
            for kw, pending in self.CASES:
                with self.subTest(names=names, **kw):
                    self.setUp()
                    self.make(names)
                    self.blank(**kw)
                    got = self.check(3, 'pending', pending=pending)
                    self.assertEqual(got['recompute']['status'], 'passed')  # 线日志照样重算，只是不算齐
                    self.assertEqual((got['bindings']['task_log'], got['bindings']['program']),
                                     ('empty' if 'log' in kw else 'recomputed', 'empty' if 'program' in kw else 'recorded_only'))

    def test_a_real_failure_is_kept(self):
        for kw, pending in self.CASES:
            with self.subTest(**kw):
                self.setUp()
                self.make(logs={'origins': failing('origins', 2)}, codes={'origins': 1})
                self.blank(**kw)
                self.assertEqual(self.check(1, 'failed', pending=pending)['recompute']['status'], 'failed')

    def test_contradictions_stay_invalid(self):
        self.make()
        (self.kept / 'task.log').write_bytes(b'')  # 只清空文件，登记没改
        self.check(2, 'invalid', ['task_log_mismatch'])
        self.blank(log=True)
        (self.kept / 'task.log').write_bytes(b'other')  # 登记是空摘要，文件却有内容
        self.assertEqual(self.check(2, 'invalid', ['task_log_mismatch'])['bindings']['task_log'], 'mismatch')
        for name, reason in (('receipt.json', 'receipt_program_mismatch'), ('summary.json', 'program_mismatch')):
            with self.subTest(name=name):  # 只有一处写成空摘要
                self.setUp()
                self.make()
                self.edit(name, lambda x: x.update(program_sha256=sample.sha(b'')))
                self.check(2, 'invalid', [reason])
        for name, reason in (('receipt.json', 'receipt_program_mismatch'), ('summary.json', 'program_mismatch')):
            with self.subTest(name=name, others='empty'):  # 登记是空摘要，有一处不是
                self.setUp()
                self.make()
                self.blank(program=True)
                self.edit(name, lambda x: x.update(program_sha256=sample.sha(b'program')))
                got = self.check(2, 'invalid', [reason], ['program_empty'])
                self.assertEqual(got['bindings']['program'], 'mismatch' if name == 'summary.json' else 'empty')

    def test_a_missing_log_stays_missing(self):
        self.make()
        (self.kept / 'task.log').unlink()
        self.check(3, 'pending', pending=['task_log_missing'])
        self.setUp()
        self.make()
        self.blank(log=True)
        (self.kept / 'task.log').unlink()
        self.check(3, 'pending', pending=['task_log_missing'])


if __name__ == '__main__':
    unittest.main()
