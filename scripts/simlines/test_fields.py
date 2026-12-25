"""制品路径和输出类型核对（#2700）。单独成文件，原测试保持不变。"""
import json, subprocess, sys, unittest

import test_simlines as base

simlines = base.simlines
OK = '''func TestArtifact(t *testing.T) {
 t.Attr("empty", ""); t.Log("plain")
 if err := os.WriteFile(t.ArtifactDir()+"/note", []byte("x"), 0o600); err != nil { t.Fatal(err) }
}
func TestOther(t *testing.T) {}
'''
LOST = 'func TestLost(t *testing.T) { t.Errorf("first\\nsecond") }\n'
ILLEGAL = ['1 个事件不合法']


class FieldsTest(unittest.TestCase):
    setUp = base.LinesTest.setUp  # 只借用准备步骤，免得原测试跑两遍

    def go_log(self, body):
        """真实 go test 日志，会写出制品。"""
        (self.repo / 'server/go.mod').write_text('module sample\n\ngo 1.26\n')  # ArtifactDir 自 1.26 起
        (self.package / 'x_test.go').write_text(base.HEAD + body)
        got = subprocess.run(('go', 'test', '-p', '1', '-count=1', '-json', '-artifacts', '.'), cwd=self.package, capture_output=True, text=True)
        self.assertEqual(got.stderr, '')
        return [json.loads(x) for x in got.stdout.splitlines()]

    def summarize(self, log):
        path = self.tmp / 'raw.json'
        path.write_text(''.join(json.dumps(x) + '\n' for x in log))
        got = subprocess.run((sys.executable, simlines.__file__, 'summarize', path), capture_output=True, text=True)
        self.assertEqual(got.stderr, '')
        return got.returncode, json.loads(got.stdout), got.stdout

    def logs(self):
        ok, bad = self.go_log(OK), self.go_log(OK + LOST)
        self.assertTrue(all(x['Path'] for log in (ok, bad) for x in log if x['Action'] == 'artifacts'))
        self.assertIn({'Key': 'empty'}, [{k: x[k] for k in ('Key', 'Value') if k in x} for x in ok])  # Go 省略空的 Value
        self.assertEqual({x.get('OutputType') for x in bad if x['Action'] == 'output'}, {None, 'frame', 'error', 'error-continue'})
        for log, want in ((ok, 0), (bad, 1)):
            code, got, _ = self.summarize(log)
            self.assertEqual((code, got['invalid'], got['pass'], got['fail']), (want, [], 2, want))
        return ok, bad

    def reject(self, log, n, event):
        code, got, text = self.summarize([*log[:n], event, *log[n + 1:]])
        self.assertEqual((code, got['invalid']), (2, ILLEGAL))
        self.assertNotIn('secret', text)

    def test_artifacts_need_a_path(self):
        # DEV-03 独立验收反例：缺 Path 或 Path 为空仍判通过。
        for log in self.logs():
            n = next(n for n, x in enumerate(log) if x['Action'] == 'artifacts')
            bare = {k: v for k, v in log[n].items() if k != 'Path'}
            for event in (bare, *({**bare, 'Path': x} for x in ('', None, 1, [], {}))):
                with self.subTest(end=log[-1]['Action'], event=event):
                    self.reject(log, n, event)
            # 只看结构：不核对路径是否存在，也不回显。
            code, got, text = self.summarize([*log[:n], {**bare, 'Path': '/secret/none'}, *log[n + 1:]])
            self.assertEqual((code, got['invalid']), (int(log[-1]['Action'] == 'fail'), []))
            self.assertNotIn('secret', text)

    def test_output_type_is_a_known_one(self):
        # 同一次验收的第三个反例：未知 OutputType 仍判通过。逐类替换真实输出事件。
        for log in self.logs():
            seen = {x.get('OutputType'): n for n, x in enumerate(log) if x['Action'] == 'output'}
            for kind, n in seen.items():
                for value in ('secret', 'Frame', 'frame ', 'errors', 'error_continue', ' ', None, 1, [], {}):
                    with self.subTest(end=log[-1]['Action'], kind=kind, value=value):
                        self.reject(log, n, {**log[n], 'OutputType': value})
                for value in ('', 'frame', 'error', 'error-continue'):
                    with self.subTest(end=log[-1]['Action'], kind=kind, value=value):
                        code, got, _ = self.summarize([*log[:n], {**log[n], 'OutputType': value}, *log[n + 1:]])
                        self.assertEqual((code, got['invalid']), (int(log[-1]['Action'] == 'fail'), []))


if __name__ == '__main__':
    unittest.main()
