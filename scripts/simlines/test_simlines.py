"""用临时小模块检查测试线判读，不编译游戏，不碰共享锁。需要 PATH 里有 Go。"""
import contextlib, hashlib, io, json, os, re, shutil, subprocess, sys, tempfile, unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).parent))
import simlines

HEAD = 'package world\nimport ("fmt"; "os"; "testing"; "time"; "testing/synctest")\nvar _ = os.Getenv\nvar _ = time.Now\nvar _ = synctest.Wait\nvar _ = fmt.Sprint\n'
ROUTE_OK = '''func TestAcceleratedTrainingRoute(t *testing.T) {
 if os.Getenv("STONEAGE_TRAINING_CAREER") != "1" { t.Skip("long training replay") }
 synctest.Test(t, func(t *testing.T) { time.Sleep(48 * time.Hour) })
 fmt.Printf("START rate=300 lv=1 gold=100 \\nSTEP s=172800 lv=140 xp=1 hp=1 state=done detail=x\\n")
}
'''
ORIGINS_OK = '''func TestTrainingOrigins(t *testing.T) {
 for _, i := range []int{0, 2, 3} { t.Run(fmt.Sprint(i), func(t *testing.T) {
  fmt.Printf("START rate=3 lv=1 gold=100 \\nLEDGER spent=1.0 wins=2\\nSTEP s=%d lv=9 xp=1 state=running detail=x\\n", 100+i)
 }) }
}
'''
# 每条线一组正常输出，格式照 336a53e0 的用例源码；%d 处填子用例名。
CAREER = 'START rate={r} lv=1 gold=100 hp=9\nSTEP s=30 lv=2 xp=1 state=running detail=\nLEDGER spent=1.0 wins=2\nSTEP s=900 lv=140 xp=1 state=done detail=\n'
GOOD = {
    'origins': 'START rate=3 lv=1 gold=100 hp=9\nLEDGER spent=1.0 wins=2\nSTEP s=900 lv=9 xp=1 state=running detail=x\n',
    'route': CAREER.format(r=300),
    'career': CAREER.format(r=3),
    'dual-fast': 'PAIR build=%d rate=300 templates=2/3\nPETS i=%d s=15 lv=2/1 xp=1/2 state=running x\nPETS i=%d s=900 lv=140/140 xp=1/2 state=done \n',
    'trio-open': 'PAIR build=%d rate=3 templates=2/3\nSTART level=1 gold=100\nEVENT autonomous start 30\nSTEP i=%d s=900 lv=25 xp=5\n'
                 'PETS i=%d s=900 lv=25/26 xp=1/2 state=running x\nLEDGER s=900 lv=25 xp=1\n',
}


def events(line, groups=None, package=simlines.PACKAGE):
    """按子用例拼一份 test2json 日志。groups 可替换某一组的输出。"""
    spec, out = simlines.LINES[line], [{'Action': 'start', 'Package': package}]
    if spec['subs'] != ('',):
        out.append({'Action': 'run', 'Package': package, 'Test': spec['test']})
    for sub in spec['subs']:
        name = f"{spec['test']}/{sub}" if sub else spec['test']
        text = (groups or {}).get(sub, GOOD[line].replace('%d', sub))
        out.append({'Action': 'run', 'Package': package, 'Test': name})
        out += [{'Action': 'output', 'Package': package, 'Test': name, 'Output': x} for x in text.splitlines(True)]
        out.append({'Action': 'pass', 'Package': package, 'Test': name})
    if spec['subs'] != ('',):
        out.append({'Action': 'pass', 'Package': package, 'Test': spec['test']})
    return out + [{'Action': 'pass', 'Package': package}]


def verdict(line, log, code=0):
    return simlines.judge(line, simlines.read_events(map(json.dumps, log)), code)


class LinesTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.repo = self.tmp / 'repo'
        self.package = self.repo / 'server/internal/world'
        self.package.mkdir(parents=True)
        (self.repo / 'server/go.mod').write_text('module sample\n\ngo 1.25\n')
        (self.tmp / 'data').mkdir()
        patch = mock.patch.dict(os.environ, {k: str(self.tmp / 'data') for k in simlines.DATA})
        patch.start()
        self.addCleanup(patch.stop)

    def git(self, *args):
        return subprocess.run(('git', '-C', self.repo, '-c', 'user.name=t', '-c', 'user.email=t@example.invalid', *args),
                              check=True, capture_output=True, text=True).stdout.strip()

    def commit(self, body):
        (self.package / 'x_test.go').write_text(HEAD + body)
        self.git('init', '-q')
        self.git('add', '.')
        self.git('commit', '-qm', 'x')
        return self.git('rev-parse', 'HEAD')

    def go(self, body, *names, slots=1):
        sha = self.commit(body)
        return simlines.run(names or ('route',), sha, self.tmp / 'out', slots, self.repo)

    def test_pass_records_virtual_time_and_memory(self):
        got = self.go(ROUTE_OK)
        line = got['lines'][0]
        self.assertEqual((got['status'], got['sha_verified'], line['virtual_seconds'], line['skip']), ('passed', True, 172800, 0), got)
        self.assertGreater(line['peak_mib'], 0)
        self.assertGreater(got['build_peak_mib'], 0)
        self.assertEqual(json.loads((self.tmp / 'out/summary.json').read_text()), got)
        self.assertFalse((self.tmp / 'out/world.test').exists())

    def test_two_lines_share_one_program(self):
        got = self.go(ROUTE_OK + ORIGINS_OK, 'route', 'origins', slots=2)
        self.assertEqual([x['status'] for x in got['lines']], ['passed', 'passed'], got)
        self.assertEqual([g['virtual_seconds'] for g in got['lines'][1]['groups']], [100, 102, 103])
        self.assertEqual(got['lines'][1]['virtual_seconds'], 305)

    def test_skip_is_not_a_pass(self):
        got = self.go('func TestAcceleratedTrainingRoute(t *testing.T) { t.Skip("no data") }\n')
        self.assertEqual(got['status'], 'invalid')
        self.assertEqual(got['lines'][0]['skipped'], [{'package': 'internal/world', 'test': 'TestAcceleratedTrainingRoute', 'reason': 'no data', 'at': 'x_test.go:7'}])

    def test_missing_test_origin_or_finish_is_invalid(self):
        for body, name in (('func TestOther(t *testing.T) {}\n', 'route'), (ORIGINS_OK.replace('0, 2, 3', '0, 2'), 'origins'),
                           (ROUTE_OK.replace('state=done', 'state=blocked'), 'route')):
            with self.subTest(body=body), tempfile.TemporaryDirectory() as out:
                got = simlines.run((name,), self.commit(body), Path(out) / 'o', 1, self.repo)
                self.assertEqual(got['status'], 'invalid', got)

    def test_failure_and_panic_are_not_passes(self):
        for body, want in (('t.Fatal("incomplete campaign")', {'failed'}), ('panic("x")', {'failed', 'invalid'}), ('os.Exit(0)', {'invalid', 'failed'})):
            with self.subTest(body=body), tempfile.TemporaryDirectory() as out:
                sha = self.commit('func TestAcceleratedTrainingRoute(t *testing.T) { ' + body + ' }\n')
                self.assertIn(simlines.run(('route',), sha, Path(out) / 'o', 1, self.repo)['status'], want)

    def test_build_failure_is_invalid(self):
        got = self.go('func broken( {}\n')
        self.assertEqual((got['status'], got['lines']), ('invalid', []))
        self.assertNotEqual(got['build_exit'], 0)

    def test_refuses_bad_requests(self):
        sha = self.commit(ROUTE_OK)
        for args in ((('route',), sha, 0), (('route',), sha, 4), (('route',), sha[:8], 1), (('route',), '0' * 40, 1), (('route', 'route'), sha, 1)):
            with self.subTest(args=args), self.assertRaises(simlines.Blocked):
                simlines.run(args[0], args[1], self.tmp / 'out', args[2], self.repo)
        (self.package / 'y.go').write_text('package world\n')
        with self.assertRaises(simlines.Blocked):
            simlines.run(('route',), sha, self.tmp / 'out', 1, self.repo)
        self.assertFalse((self.tmp / 'out').exists())

    def test_exported_tree_reports_unverified_commit(self):
        (self.package / 'x_test.go').write_text(HEAD + ROUTE_OK)
        got = simlines.run(('route',), 'a' * 40, self.tmp / 'out', 1, self.repo)
        self.assertEqual((got['status'], got['sha_verified']), ('passed', False))

    def test_every_line_accepts_its_real_format(self):
        for line, spec in simlines.LINES.items():
            with self.subTest(line=line):
                groups, invalid, status = verdict(line, events(line))
                self.assertEqual((status, invalid), ('passed', []))
                self.assertEqual([g['virtual_seconds'] for g in groups], [900] * len(spec['subs']))

    def test_each_group_needs_its_own_evidence(self):
        for line, spec in simlines.LINES.items():
            for sub in spec['subs']:
                good = GOOD[line].replace('%d', sub).splitlines(True)
                other = GOOD[line].replace('%d', '7')
                bad = [''] + [''.join(good[:1]), ''.join(good[1:]), ''.join(reversed(good)), ''.join(good).replace('s=900 ', 's=0 ')]
                bad += [other] if '%d' in GOOD[line] else []
                for text in bad:
                    with self.subTest(line=line, sub=sub, text=text):
                        _, invalid, status = verdict(line, events(line, {sub: text}))
                        self.assertEqual(status, 'invalid', invalid)
                        self.assertTrue(any(spec['test'] in x for x in invalid), invalid)

    def test_groups_must_match_the_catalog_exactly(self):
        # DEV-03 验收反例 1：origins 多出第 4 组仍判通过。
        for line, spec in simlines.LINES.items():
            log, package = events(line), simlines.PACKAGE
            proof = GOOD[line].replace('%d', '9').splitlines(True)
            for name, text in ((f"{spec['test']}/9", ['no start, ledger or endpoint evidence\n']), (f"{spec['test']}/9", proof),
                               (f"{spec['test']}/{spec['subs'][0] or 0}#01", proof), ('TestOther', [])):
                for end in ('pass', 'fail', 'skip'):
                    more = [{'Action': 'run', 'Package': package, 'Test': name},
                            *({'Action': 'output', 'Package': package, 'Test': name, 'Output': x} for x in text),
                            {'Action': end, 'Package': package, 'Test': name}]
                    with self.subTest(line=line, name=name, end=end):
                        _, invalid, status = verdict(line, log[:-2] + more + log[-2:])
                        self.assertEqual(status, 'invalid')
                        self.assertIn(f'不在固定目录里的用例 {package}.{name}', invalid)
            # 另一个包里的同名用例也不是本线的证据。
            self.assertEqual(verdict(line, log + events(line, package='other'))[2], 'invalid')
            for sub in spec['subs']:
                name = f"{spec['test']}/{sub}" if sub else spec['test']
                lost = [x for x in log if x.get('Test') != name]
                twice = log[:-1] + [x for x in log if x.get('Test') == name] + log[-1:]
                with self.subTest(line=line, sub=sub):
                    self.assertEqual(verdict(line, lost)[2], 'invalid')
                    self.assertEqual(verdict(line, twice)[2], 'invalid')

    def test_summarize_accepts_any_test_name(self):
        # 固定目录只管定向线，通用 full 日志照旧按包汇总。
        extra = [{'Action': x, 'Package': 'A', 'Test': 'TestTrainingOrigins/4'} for x in ('run', 'pass')]
        log = events('origins', package='A')
        self.assertEqual(self.summarize(log[:-2] + extra + log[-2:])[0], 0)

    def cli(self, *args, **env):
        """从合成仓库里的副本走命令行，返回退出码和标准输出里的 JSON。"""
        tool = self.repo / 'scripts/simlines/simlines.py'
        tool.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy(simlines.__file__, tool)
        got = subprocess.run((sys.executable, '-B', tool, *map(str, args)), capture_output=True, text=True, cwd=self.tmp,
                             env={**os.environ, **env})
        self.assertNotIn('Traceback', got.stderr)
        return got.returncode, json.loads(got.stdout), got.stdout + got.stderr

    def test_exit_codes_tell_blocked_from_failed(self):
        fail = 'func TestAcceleratedTrainingRoute(t *testing.T) { t.Fatal("incomplete campaign") }\n'
        for name, body, want in (('ok', ROUTE_OK, (0, 'passed')), ('bad', fail, (1, 'failed')),
                                 ('none', 'func TestOther(t *testing.T) {}\n', (2, 'invalid'))):
            with self.subTest(name=name):
                (self.package / 'x_test.go').write_text(HEAD + body)
                code, got, _ = self.cli('run', 'route', '--sha', 'a' * 40, '--out', self.tmp / name, '--slots-held', 1)
                self.assertEqual((code, got['status'], got['executed'], got['stage']), (*want, True, 'run'))
        (self.package / 'x_test.go').write_text('package world\nfunc broken( {}\n')
        code, got, _ = self.cli('run', 'route', '--sha', 'a' * 40, '--out', self.tmp / 'broken', '--slots-held', 1)
        self.assertEqual((code, got['status'], got['executed'], got['stage'], got['reason']), (2, 'invalid', False, 'build', '编译失败'))

    def test_missing_data_is_blocked_and_leaves_a_summary(self):
        # DEV-03 验收反例 2：缺数据时退出 1，像用例失败，也没有摘要。
        (self.package / 'x_test.go').write_text(HEAD + ROUTE_OK)
        for n, name in enumerate(simlines.DATA):
            for m, value in enumerate(('', str(self.tmp / 'secret-place'), str(self.package / 'x_test.go'))):
                with self.subTest(name=name, value=value):
                    out = self.tmp / f'o{n}{m}'
                    code, got, said = self.cli('run', 'route', '--sha', 'a' * 40, '--out', out, '--slots-held', 1, **{name: value})
                    self.assertEqual((code, got['status'], got['executed'], got['stage']), (2, 'blocked', False, 'data'))
                    self.assertEqual((got['reason'], got['lines']), (f'缺少数据目录 {name}', []))
                    self.assertNotIn(str(self.tmp), said)
                    self.assertEqual(json.loads((out / 'summary.json').read_text()), got)
                    self.assertEqual([x.name for x in out.iterdir()], ['summary.json'])

    def test_missing_go_is_blocked(self):
        (self.package / 'x_test.go').write_text(HEAD + ROUTE_OK)
        code, got, _ = self.cli('run', 'route', '--sha', 'a' * 40, '--out', self.tmp / 'o', '--slots-held', 1, PATH='/nonexistent')
        self.assertEqual((code, got['status'], got['executed'], got['stage']), (2, 'blocked', False, 'build'))
        self.assertEqual(json.loads((self.tmp / 'o/summary.json').read_text()), got)

    def broken_popen(self, *errors):
        """按命令里的字样让启动失败，其余照常。返回补丁和真正启动过的测试进程。"""
        real, started = subprocess.Popen, []

        def popen(command, *args, **kw):
            said = ' '.join(map(str, command))
            for mark, error in errors:
                if mark in said:
                    raise error
            proc = real(command, *args, **kw)
            if '-test.run' in said:
                started.append(proc)
            return proc
        return mock.patch.object(simlines.subprocess, 'Popen', popen), started

    def main(self, sha, *names, slots=1):
        """在本进程里走命令行入口，核对标准输出与落盘一致。"""
        out, said = Path(tempfile.mkdtemp(dir=self.tmp)) / 'o', io.StringIO()
        argv = ['simlines.py', 'run', *names, '--sha', sha, '--out', str(out), '--slots-held', str(slots)]
        run = simlines.run
        with mock.patch.object(sys, 'argv', argv), mock.patch.object(simlines, 'run', lambda *a: run(*a, self.repo)), contextlib.redirect_stdout(said):
            code = simlines.main()
        got = json.loads(said.getvalue())
        self.assertEqual(json.loads((out / 'summary.json').read_text()), got)
        self.assertNotIn('secret', said.getvalue())
        return code, got

    def test_program_that_never_started_is_not_executed(self):
        # PR #2707 第三次复审反例 1：编译成功，但测试进程一次也没启动。
        sha = self.commit(ROUTE_OK)
        for error, want in ((PermissionError(13, 'secret'), ('blocked', False, 'start')), (RuntimeError('secret'), ('invalid', None, 'run'))):
            patch, started = self.broken_popen(('^TestAcceleratedTrainingRoute$', error))
            with self.subTest(error=error), patch:
                code, got = self.main(sha, 'route')
                self.assertEqual((code, got['status'], got['executed'], got['stage'], started), (2, *want, []))
                self.assertEqual([(x['line'], x['status'], x['executed'], x['reason']) for x in got['lines']],
                                 [('route', want[0], want[1], type(error).__name__)])
                self.assertEqual((got['build_exit'], len(got['program_sha256'])), (0, 64))

    def test_one_line_failing_to_start_keeps_the_others(self):
        # PR #2707 第三次复审反例 1：先跑完的线不能跟着丢。
        fail = ORIGINS_OK.replace('t.Run(', 't.Error("lost"); t.Run(')
        for body, kept in ((ORIGINS_OK, 'passed'), (fail, 'failed')):
            sha = self.commit(ROUTE_OK + body)
            for names, slots in ((('origins', 'route'), 1), (('route', 'origins'), 1), (('origins', 'route'), 2)):
                patch, started = self.broken_popen(('^TestAcceleratedTrainingRoute$', PermissionError(13, 'secret')))
                with self.subTest(kept=kept, names=names, slots=slots), patch:
                    code, got = self.main(sha, *names, slots=slots)
                    self.assertEqual((code, got['status'], got['executed'], len(started)), (2, 'invalid', True, 1))
                    self.assertEqual([x['line'] for x in got['lines']], list(names))
                    line = {x['line']: x for x in got['lines']}
                    self.assertEqual((line['origins']['status'], line['origins']['executed'], line['origins']['virtual_seconds']), (kept, True, 305))
                    self.assertEqual((line['route']['status'], line['route']['executed'], line['route']['stage']), ('blocked', False, 'start'))

    def test_error_after_start_is_executed_and_leaves_no_process(self):
        sha, wait4 = self.commit(ROUTE_OK.replace('fmt.Printf', 'time.Sleep(time.Minute); fmt.Printf')), os.wait4
        patch, started = self.broken_popen()

        def broken(pid, options):
            if started and started[0].pid == pid and started[0].returncode is None:
                raise OSError(5, 'secret')
            return wait4(pid, options)
        with patch, mock.patch.object(simlines.os, 'wait4', broken):
            code, got = self.main(sha, 'route')
        line = got['lines'][0]
        self.assertEqual((code, got['status'], got['executed'], line['executed'], line['stage'], line['reason']), (2, 'invalid', True, True, 'run', 'OSError'))
        self.assertEqual(started[0].returncode, -9)

    def test_error_after_the_run_keeps_what_is_known(self):
        sha = self.commit(ROUTE_OK)
        patch, started = self.broken_popen(('test2json -p', OSError(28, 'secret')))
        with patch:
            code, got = self.main(sha, 'route')
        line = got['lines'][0]
        self.assertEqual((code, got['status'], got['executed'], line['stage'], line['exit'], len(started)), (2, 'invalid', True, 'report', 0, 1))
        self.assertGreater(line['peak_mib'], 0)

    def test_error_between_build_and_start_is_not_executed(self):
        sha = self.commit(ROUTE_OK + ORIGINS_OK)
        with mock.patch.object(simlines, 'sha256', side_effect=OSError(5, 'secret')):
            code, got = self.main(sha, 'route', 'origins')
        self.assertEqual((code, got['status'], got['executed'], got['stage']), (2, 'invalid', False, 'start'))
        self.assertEqual([(x['line'], x['executed']) for x in got['lines']], [('route', False), ('origins', False)])

    def test_line_never_reached_is_listed(self):
        sha, submit = self.commit(ROUTE_OK + ORIGINS_OK), simlines.cf.ThreadPoolExecutor.submit

        def limited(pool, fn, receipt):
            if receipt['line'] == 'origins':
                raise RuntimeError('secret')
            return submit(pool, fn, receipt)
        with mock.patch.object(simlines.cf.ThreadPoolExecutor, 'submit', limited):
            code, got = self.main(sha, 'route', 'origins')
        self.assertEqual((code, got['status'], got['executed'], got['reason']), (2, 'invalid', True, 'RuntimeError'))
        self.assertEqual([(x['line'], x['status'], x['executed']) for x in got['lines']], [('route', 'passed', True), ('origins', 'blocked', False)])

    def test_unwritable_summary_still_returns_results(self):
        sha = self.commit(ROUTE_OK)
        with mock.patch.object(simlines.Path, 'replace', side_effect=OSError(28, 'secret')):
            got = simlines.run(('route',), sha, self.tmp / 'o', 1, self.repo)
        self.assertEqual((got['status'], got['executed'], got['lines'][0]['status']), ('invalid', True, 'passed'))
        self.assertFalse((self.tmp / 'o/summary.json').exists())

    def test_refusal_before_output_is_parsable_and_writes_nothing(self):
        sha, taken = self.commit(ROUTE_OK), self.tmp / 'taken'
        taken.mkdir()
        (taken / 'summary.json').write_text('keep')
        (self.tmp / 'file').write_text('keep')
        (self.tmp / 'link').symlink_to(self.tmp / 'elsewhere')
        ok = dict(line='route', sha=sha, out=self.tmp / 'o', slots=1)
        cases = [(dict(line='secret-line'), 'arguments'), (dict(sha=sha[:8]), 'arguments'), (dict(sha=sha.upper()), 'arguments'),
                 (dict(slots=0), 'arguments'), (dict(slots=4), 'arguments'), (dict(slots='secret-n'), 'arguments'), (dict(sha='0' * 40), 'commit'),
                 (dict(out=self.repo / 'o'), 'output'), (dict(out=taken), 'output'), (dict(out=self.tmp / 'file'), 'output'),
                 (dict(out=self.tmp / 'no/such'), 'output'), (dict(out=self.tmp / 'file/x'), 'output'), (dict(out=self.tmp / 'link'), 'output')]
        (self.repo / '.git/info/exclude').write_text('scripts/\n')
        before = sorted(map(str, self.tmp.iterdir()))
        for change, stage in cases:
            with self.subTest(change=change):
                a = {**ok, **change}
                code, got, said = self.cli('run', a['line'], '--sha', a['sha'], '--out', a['out'], '--slots-held', a['slots'])
                self.assertEqual((code, got['status'], got['executed'], got['stage']), (2, 'blocked', False, stage))
                self.assertTrue(got['reason'])
                self.assertNotIn('secret', said)
                self.assertNotIn(str(self.tmp), said)
        for args in (('run', 'route', 'route', '--sha', sha, '--out', self.tmp / 'o', '--slots-held', 1), ('run',), (), ('summarize', self.tmp / 'gone'),
                     ('summarize', self.tmp)):
            with self.subTest(args=args):
                code, got, said = self.cli(*args)
                self.assertEqual((code, got['status'], got['executed']), (2, 'blocked', False))
                self.assertNotIn(str(self.tmp), said)
        self.assertEqual(sorted(map(str, self.tmp.iterdir())), before)
        self.assertEqual([(taken / 'summary.json').read_text(), (self.tmp / 'file').read_text()], ['keep', 'keep'])
        self.assertEqual([x.name for x in taken.iterdir()], ['summary.json'])

    def test_later_unfinished_progress_overrides_an_early_finish(self):
        text = GOOD['route'] + 'STEP s=960 lv=140 xp=1 state=blocked detail=\n'
        self.assertEqual(verdict('route', events('route', {'': text}))[2], 'invalid')

    def test_dual_groups_cannot_share_evidence(self):
        # PR #2707 独审反例 1：只有第 0 组有输出，三组都返回。
        got = self.go('''func TestAcceleratedDualPetTraining(t *testing.T) {
 for i := range 3 { t.Run(fmt.Sprint(i), func(t *testing.T) { if i == 0 {
  fmt.Print("PAIR build=0 rate=300 templates=2/3\\nSTEP i=0 s=120 lv=140 xp=5\\nPETS i=0 s=120 lv=140/140 xp=1/2 state=done \\n") } }) }
}
''', 'dual-fast')
        line = got['lines'][0]
        self.assertEqual((got['status'], line['pass'], line['virtual_seconds']), ('invalid', 4, None), got)
        self.assertEqual([g['virtual_seconds'] for g in line['groups']], [120, None, None])

    def summarize(self, log):
        path = self.tmp / 'full.json'
        path.write_text(''.join(json.dumps(x) + '\n' for x in log))
        got = subprocess.run((sys.executable, simlines.__file__, 'summarize', path), capture_output=True, text=True)
        return got.returncode, json.loads(got.stdout)

    def test_truncated_package_after_a_complete_one(self):
        # PR #2707 独审反例 2：A 完整，B 在用例通过后截断。
        a, b = events('route', package='A'), events('route', package='B')
        self.assertEqual(self.summarize(a + b)[0], 0)
        code, got = self.summarize(a + b[:-1])
        self.assertEqual((code, got['pass'], got['packages']), (2, 2, 2))
        self.assertEqual(got['invalid'], ['1 个包没有完整的开始和结束'])

    def test_any_dropped_boundary_event_is_invalid(self):
        log = events('origins', package='A') + events('route', package='B')
        for n, event in enumerate(log):
            if event['Action'] != 'output':
                with self.subTest(event=event):
                    self.assertEqual(self.summarize(log[:n] + log[n + 1:])[0], 2)
        for n in range(len(log)):
            # 整包缺失无法从日志本身发现，留给执行器核对。
            if n != len(events('origins')):
                self.assertEqual(self.summarize(log[:n])[0], 2, n)

    def test_only_legal_go_events_are_evidence(self):
        # PR #2707 第三次复审反例 2：未知动作判通过，Output 为 null 时异常退出 1。
        ok = self.real_log('func TestOK(t *testing.T) { t.Attr("k", "v"); t.Run("p", func(t *testing.T) { t.Parallel() }) }\n')
        self.assertLessEqual({'start', 'run', 'attr', 'pause', 'cont', 'output', 'pass'}, {x['Action'] for x in ok})
        bad = self.real_log('func TestOK(t *testing.T) { t.Error("lost") }\n')
        broken = self.real_log('func TestOK(t *testing.T) { x }\n')
        self.assertLessEqual({'build-output', 'build-fail'}, {x['Action'] for x in broken})
        note = [{'ImportPath': 'x', 'Action': 'build-output', 'Output': 'note\n'}]
        for log, want in ((ok, 0), (note + ok, 0), (bad, 1), (note + bad, 1), (broken, 2), (ok + broken, 2), (broken[-1:] + ok, 2)):
            self.assertEqual(self.summarize(log)[0], want)
        self.assertEqual(self.summarize(broken)[1]['invalid'][0], '编译失败')

        at = next(n for n, x in enumerate(ok) if x['Action'] == 'run') + 1
        test = {'Package': ok[at]['Package'], 'Test': 'TestOK'}
        out = {**test, 'Action': 'output', 'Output': 'secret\n'}
        cases = [{**test, 'Action': x, 'Output': 'secret'} for x in ('oops', 'Output', 'PASS', '', None, 1, True, [], {})]
        cases += [{**out, 'Output': x} for x in (None, 1, True, [], {}, '\ud800secret')]
        cases += [{**out, k: x} for k in ('Package', 'Test') for x in (None, 1, '', [], {}, '\ud800')]
        cases += [{**out, k: x} for k in ('Time', 'OutputType', 'FailedBuild', 'Key', 'Value', 'Path', 'ImportPath') for x in (None, 1, [])]
        cases += [{**out, 'Elapsed': x} for x in (None, 'secret', True, [])]
        cases += [{k: v for k, v in out.items() if k != gone} for gone in ('Action', 'Package', 'Output')]
        cases += [{'Package': test['Package'], 'Action': x} for x in ('run', 'pause', 'cont', 'bench', 'attr', 'artifacts')]
        cases += [{**test, 'Action': 'start'}, {'Action': 'build-fail'}, {'Action': 'build-output', 'ImportPath': 'x'},
                  {'Action': 'build-output', 'ImportPath': 'x', 'Output': None}, [], ['Action'], 'Action', 1, None]
        for log, name in ((ok, 'ok'), (bad, 'bad')):
            for event in cases:
                with self.subTest(log=name, event=event):
                    code, got = self.summarize(log[:at] + [event] + log[at:])
                    self.assertEqual((code, got['invalid']), (2, ['1 个事件不合法']))
                    self.assertNotIn('secret', json.dumps(got))
        lines = [json.dumps(x) for x in ok]
        for text in ('secret', '[' * 100000, '{"Action":"output","Action":"pass","Package":"secret"}', '{"Action":"output"', '\ufeff{}'):
            with self.subTest(text=text[:40]):
                got = simlines.read_events([*lines[:at], text, *lines[at:]])
                self.assertEqual(got['invalid'], ['1 行不是 JSON'])

    def test_same_test_name_in_two_packages(self):
        a, b = events('route', package='A'), events('route', package='B')
        a[-2]['Action'] = a[-1]['Action'] = 'fail'
        b[-2]['Action'] = 'skip'
        code, got = self.summarize(a + b)
        self.assertEqual((code, got['failed'], got['skipped'][0]['package']), (1, ['A.TestAcceleratedTrainingRoute'], 'B'))

    def test_repeated_run_cannot_hide_a_failure(self):
        log = events('route', package='A')
        log[-2]['Action'] = 'fail'
        code, got = self.summarize(log[:-1] + events('route', package='A')[1:])
        self.assertEqual((code, got['fail']), (2, 1))

    def real_log(self, body):
        """临时包的真实 go test -json 日志。"""
        (self.package / 'x_test.go').write_text(HEAD + body)
        got = subprocess.run(('go', 'test', '-count=1', '-p', '1', '-json', './internal/world'), cwd=self.repo / 'server',
                             capture_output=True, text=True)
        return [json.loads(x) for x in got.stdout.splitlines()]

    def test_skip_reason_is_the_last_log_before_skip(self):
        # PR #2707 复审反例 1：准备日志不能顶替跳过原因。
        code, got = self.summarize(self.real_log('''func TestSkip(t *testing.T) {
 for range 5 { t.Log("setup") }
 t.Skip("need-fixture-Z\\nmore")
}
func TestSkipAfterPrint(t *testing.T) { t.Log("setup"); fmt.Print("half "); t.Skip("need-Y") }
func TestSilent(t *testing.T) { t.Log("setup"); fmt.Println("noise"); t.SkipNow() }
'''))
        self.assertEqual((code, got['invalid']), (0, []))
        self.assertEqual({x['test']: x['reason'] for x in got['skipped']},
                         {'TestSkip': 'need-fixture-Z more', 'TestSkipAfterPrint': 'need-Y', 'TestSilent': '未知'})
        self.assertNotIn('setup', json.dumps(got))

    def test_named_output_needs_its_boundary_events(self):
        # PR #2707 复审反例 2：删掉用例的开始和终态，只剩输出。
        log = self.real_log('func TestOK(t *testing.T) {}\nfunc TestSkip(t *testing.T) { t.Skip("x") }\n')
        self.assertEqual(self.summarize(log)[0], 0)
        cut = [x for x in log if x.get('Test') != 'TestSkip' or x['Action'] == 'output']
        self.assertEqual(len(log) - len(cut), 2)
        code, got = self.summarize(cut)
        self.assertEqual(code, 2, got)
        moved = [log[0], log[-1], *log[1:-1]]
        self.assertEqual((log[0]['Action'], log[-1]['Action']), ('start', 'pass'))
        self.assertEqual(self.summarize(moved)[0], 2)

    def test_event_order_in_parallel_and_interleaved_logs(self):
        log = self.real_log('''func TestP(t *testing.T) {
 for i := range 3 { t.Run(fmt.Sprintf("a/%d", i), func(t *testing.T) { t.Parallel(); fmt.Println("p"); t.Log("l") }) }
 fmt.Println("parent")
}
func TestQ(t *testing.T) { t.Parallel(); t.Run("x", func(t *testing.T) { t.Skip("q") }) }
''')
        other = [{**x, 'Package': 'B'} for x in log]
        mixed = [x for pair in zip(log, other) for x in pair]
        for good in (log, mixed):
            code, got = self.summarize(good)
            self.assertEqual((code, got['invalid']), (0, []))
        # 包终态提前到任何位置，或用例终态提前到自己的输出之前，都不接受。
        for n in range(1, len(mixed) - 2):
            self.assertEqual(self.summarize(mixed[:n] + [mixed[-1]] + mixed[n:-1])[0], 2, n)
        end = next(n for n, x in enumerate(log) if x['Action'] == 'pass' and x.get('Test') == 'TestP/a/0')
        self.assertEqual(self.summarize(log[:end - 1] + [log[end], log[end - 1]] + log[end + 1:])[0], 2)
        # 最外层用例整个消失，只剩子用例。
        self.assertEqual(self.summarize([x for x in log if x.get('Test') != 'TestP'])[0], 2)

    def test_summarize_hashes_what_it_read(self):
        # 日志来自管道时只能读一次，摘要不能是空文件的。
        data = ''.join(json.dumps(x) + '\n' for x in events('route'))
        got = subprocess.run((sys.executable, simlines.__file__, 'summarize', '/dev/stdin'), input=data, capture_output=True, text=True)
        self.assertEqual(json.loads(got.stdout)['log_sha256'], hashlib.sha256(data.encode()).hexdigest())

    def test_trio_levels_come_from_one_moment(self):
        # PR #2707 复审反例 3：人先达标，后来的宠物达标但人掉级且任务受阻。
        head = 'PAIR build=0 rate=3 templates=2/3\nEVENT autonomous start 30\n'
        step, pets = 'STEP i=0 s={} lv={} xp=5\n', 'PETS i=0 s={} lv={} xp=1/2 state={} x\n'
        good = step.format(920, 25) + pets.format(920, '25/26', 'running')
        for text, want in ((good, 'passed'), (step.format(900, 24) + pets.format(900, '24/24', 'running') + good, 'passed'),
                           (step.format(900, 25) + step.format(920, 24) + pets.format(920, '25/26', 'blocked'), 'invalid'),
                           (step.format(900, 25) + step.format(920, 24) + pets.format(920, '25/26', 'running'), 'invalid'),
                           (step.format(900, 25) + pets.format(920, '25/26', 'running'), 'invalid'),
                           (step.format(920, 25) + pets.format(920, '25/24', 'running'), 'invalid'),
                           (step.format(920, 25) + pets.format(920, '25/26', 'blocked'), 'invalid'),
                           (step.format(920, 25) + pets.format(920, '25/26', 'blocked state=running'), 'invalid'),
                           (good + step.format(935, 25), 'invalid'),
                           (pets.format(920, '25/26', 'running') + step.format(920, 25), 'invalid')):
            with self.subTest(text=text):
                self.assertEqual(verdict('trio-open', events('trio-open', {'0': head + text}))[2], want)

    def test_noisy_log(self):
        self.assertTrue(simlines.read_events(['panic: x'])['invalid'])

    def fake_tool(self, name, script):
        """在 PATH 前面放一个会失败的工具，其余参数转给真工具。"""
        real, folder = shutil.which(name), self.tmp / 'bin'
        folder.mkdir()
        (folder / name).write_text(f'#!/bin/sh\n{script}\nexec {real} "$@"\n')
        (folder / name).chmod(0o755)
        return mock.patch.dict(os.environ, PATH=f"{folder}:{os.environ['PATH']}")

    def test_failed_log_conversion_is_invalid(self):
        sha = self.commit(ROUTE_OK)
        with self.fake_tool('go', 'if [ "$2" = test2json ]; then "$(dirname "$0")/real" "$@"; exit 3; fi'):
            os.symlink(shutil.which('go', path=os.environ['PATH'].split(':', 1)[1]), self.tmp / 'bin/real')
            got = simlines.run(('route',), sha, self.tmp / 'out', 1, self.repo)
        self.assertEqual((got['status'], got['lines'][0]['invalid']), ('invalid', ['日志转换失败，退出码 3']), got)

    def test_git_failure_refuses_to_run(self):
        # PR #2707 独审反例 3：git status 报错且没有输出。
        sha = self.commit(ROUTE_OK)
        for verb in ('status', 'rev-parse'):
            with self.subTest(verb=verb):
                shutil.rmtree(self.tmp / 'bin', ignore_errors=True)
                with self.fake_tool('git', f'[ "$3" = {verb} ] && exit 128'), self.assertRaises(simlines.Blocked) as stop:
                    simlines.run(('route',), sha, self.tmp / 'out', 1, self.repo)
                self.assertIn(verb, str(stop.exception))
        self.assertFalse((self.tmp / 'out').exists())

    def test_catalog_matches_sources(self):
        root = simlines.ROOT / 'server/internal/world'
        if not root.is_dir():
            self.skipTest('稀疏检出，没有服务端源码')
        source = ''.join(p.read_text() for p in root.glob('*_test.go'))
        for name, spec in simlines.LINES.items():
            self.assertTrue(re.search(rf"func {spec['test']}\(", source), name)
        for text in ('START rate=%.0f lv=%d gold=%d ', 'LEDGER spent=%.1f ', 'STEP s=%d lv=%d ', 'state=%s detail=%s',
                     'PAIR build=%d rate=%.0f ', 'EVENT autonomous start %d', 'STEP i=%d s=%d lv=%d ', 'PETS i=%d s=%d lv=%d/%d '):
            self.assertIn('Printf("' + text if text[0].isupper() else text, source)
        # 跳过原因取最后一条日志，前提是仓库用例都用 Skip 或 Skipf 写原因。
        every = ''.join(p.read_text() for p in (simlines.ROOT / 'server').rglob('*_test.go'))
        self.assertNotRegex(every, r'\.SkipNow\(|\.Skipf?\(\)')


if __name__ == '__main__':
    unittest.main()
