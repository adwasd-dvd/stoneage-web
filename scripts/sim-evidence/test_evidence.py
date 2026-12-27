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
                            self.edit('receipt.json', lambda x: x.update(status='passed', exit=0))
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


if __name__ == '__main__':
    unittest.main()
