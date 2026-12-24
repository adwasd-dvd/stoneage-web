"""耗时数值核对（#2700）。单独成文件，原测试保持不变。"""
import json, shutil, subprocess, sys, unittest

import test_simlines as base

simlines = base.simlines


class ElapsedTest(unittest.TestCase):
    # 只借用准备步骤，不继承，免得原测试跑两遍。
    setUp, git, commit, fake_tool = (getattr(base.LinesTest, name) for name in ('setUp', 'git', 'commit', 'fake_tool'))

    def test_elapsed_must_be_a_json_number_in_range(self):
        # PR #2707 第四次复审反例：非法耗时的终态仍作通过或失败证据。
        noise, illegal = ['1 行不是 JSON'], ['1 个事件不合法']
        bad = {**dict.fromkeys(('NaN', 'Infinity', '-Infinity'), noise),
               **dict.fromkeys(('1e400', '-1e400', '-1', '-0.001', '1' + '0' * 400, 'null', 'true', '"NaN"'), illegal)}
        good = ('0', '0.1', '1e-3', '0.00', '3600', None)
        path = self.tmp / 'raw.json'
        for end, exits in (('pass', 0), ('fail', 1)):
            for at in (2, 3):  # 用例终态、包终态
                for value in (*bad, *good):
                    lines = ['{"Action":"start","Package":"p"}', '{"Action":"run","Package":"p","Test":"TestOK"}',
                             f'{{"Action":"{end}","Package":"p","Test":"TestOK"}}', f'{{"Action":"{end}","Package":"p"}}']
                    if value is not None:
                        lines[at] = lines[at][:-1] + f',"Elapsed":{value}}}'
                    path.write_text('\n'.join(lines) + '\n')
                    with self.subTest(end=end, at=at, value=value and value[:9]):
                        got = subprocess.run((sys.executable, simlines.__file__, 'summarize', path), capture_output=True, text=True)
                        report = json.loads(got.stdout)
                        self.assertEqual((got.returncode, got.stderr), (2 if value in bad else exits, ''))
                        self.assertEqual(report['invalid'][:1], bad.get(value, [])[:1])
                        if value in bad:  # 这个事件不充作终态，也不回显
                            self.assertEqual((report[end], len(report['invalid'])), (1 if at == 3 else 0, 2))
                            self.assertNotIn(f'"Elapsed":{value}', got.stdout.replace(' ', ''))
        # 其他位置的非 JSON 常量同样不收。
        got = simlines.read_events([*lines[:3], '{"Action":"pass","Package":"p","x":[NaN]}'])
        self.assertEqual(got['invalid'][0], noise[0])

    def test_run_rejects_illegal_elapsed(self):
        # run 与 summarize 共用判读。test2json 不带 -t 时不写耗时，这里给终态补上。
        real = shutil.which('go')
        for n, (body, exits) in enumerate(((base.ROUTE_OK, 'passed'), (base.ROUTE_OK.replace(' fmt.Printf', ' t.Error("lost"); fmt.Printf'), 'failed'))):
            sha = self.commit(body)
            for value, want in (('0.5', exits), ('NaN', 'invalid'), ('1e400', 'invalid'), ('-1', 'invalid')):
                shutil.rmtree(self.tmp / 'bin', ignore_errors=True)
                script = f"""if [ "$2" = test2json ]; then {real} "$@" | sed '/"Action":"\\(pass\\|fail\\)"/s/}}$/,"Elapsed":{value}}}/'; exit 0; fi"""
                with self.subTest(body=n, value=value), self.fake_tool('go', script):
                    got = simlines.run(('route',), sha, self.tmp / f'out{n}{value}', 1, self.repo)
                    self.assertEqual((got['status'], got['executed']), (want, True), got)
                    self.assertIn(f'"Elapsed":{value}', (self.tmp / f'out{n}{value}/route/test.json').read_text())


if __name__ == '__main__':
    unittest.main()
