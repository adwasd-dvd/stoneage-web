"""用临时小模块检查测试线判读，不编译游戏，不碰共享锁。需要 PATH 里有 Go。"""
import json, os, re, subprocess, sys, tempfile, unittest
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
 for _, i := range []int{0, 2, 3} { t.Run(fmt.Sprint(i), func(t *testing.T) { fmt.Println("START rate=3 lv=1 gold=100") }) }
}
'''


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

    def test_skip_is_not_a_pass(self):
        got = self.go('func TestAcceleratedTrainingRoute(t *testing.T) { t.Skip("no data") }\n')
        self.assertEqual(got['status'], 'invalid')
        self.assertEqual(got['lines'][0]['skipped'], [{'test': 'TestAcceleratedTrainingRoute', 'reason': 'no data'}])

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
            with self.subTest(args=args), self.assertRaises(SystemExit):
                simlines.run(args[0], args[1], self.tmp / 'out', args[2], self.repo)
        (self.package / 'y.go').write_text('package world\n')
        with self.assertRaises(SystemExit):
            simlines.run(('route',), sha, self.tmp / 'out', 1, self.repo)
        self.assertFalse((self.tmp / 'out').exists())

    def test_exported_tree_reports_unverified_commit(self):
        (self.package / 'x_test.go').write_text(HEAD + ROUTE_OK)
        got = simlines.run(('route',), 'a' * 40, self.tmp / 'out', 1, self.repo)
        self.assertEqual((got['status'], got['sha_verified']), ('passed', False))

    def test_truncated_or_noisy_log(self):
        run = json.dumps({'Action': 'run', 'Package': 'p', 'Test': 'T'})
        self.assertEqual(len(simlines.read_events([run])['invalid']), 2)
        self.assertTrue(simlines.read_events(['panic: x'])['invalid'])

    def test_catalog_matches_sources(self):
        root = simlines.ROOT / 'server/internal/world'
        if not root.is_dir():
            self.skipTest('稀疏检出，没有服务端源码')
        source = ''.join(p.read_text() for p in root.glob('*_test.go'))
        for name, spec in simlines.LINES.items():
            self.assertTrue(re.search(rf"func {spec['test']}\(", source), name)


if __name__ == '__main__':
    unittest.main()
