import contextlib
import fcntl
import json
import select
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from preflight import Binding, Isolation, MAX_REQUEST, preflight

BASE = '336a53e007c487f22d809f032e4efbafb7120007'
CANDIDATE = 'a216ad41b8f43846a8957263dfce092095ab434e'


def request(sha=BASE, task='lock-probe', **extra):
    return json.dumps(dict(sha=sha, task=task, **extra)).encode()


class PreflightTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.fake_lock = Path(tmp.name) / 'synthetic.lock'
        self.fake_lock.touch(exist_ok=False)

    @contextlib.contextmanager
    def lease(self):
        # Fresh open description in each job; explicitly no O_CREAT.
        with self.fake_lock.open('rb') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            yield

    def test_rejects_non_preset_sha_task_path_command_and_ambiguous_json(self):
        def forbidden():
            self.fail('invalid request reached executor binding')

        binding = Binding(forbidden, None)
        bad = (
            request(sha=BASE[:8]), request(sha='0' * 40), request(sha='a' * 64),
            request(sha='../server'), request(task='sh'), request(task='go-suite; id'),
            request(path='.'), request(command=['go']), request(sha=[]), request(task={}),
            b'{"task":"a","task":"b","sha":"' + BASE.encode() + b'"}',
            b'[]', b'\xff', b' ' * (MAX_REQUEST + 1), b'[' * MAX_REQUEST,
        )
        for raw in bad:
            with self.subTest(raw=raw[:80]):
                self.assertEqual(preflight(raw, binding), (2, {
                    'status': 'rejected', 'reason': 'invalid-request', 'test_executed': False,
                }))

    def test_standalone_blocks_both_pinned_shas_without_binding(self):
        script = Path(__file__).with_name('preflight.py')
        for sha in (BASE, CANDIDATE):
            proc = subprocess.run([sys.executable, script], input=request(sha, 'go-suite'),
                                  capture_output=True, timeout=5)
            self.assertEqual(proc.returncode, 3, proc.stderr)
            self.assertEqual(json.loads(proc.stdout), {
                'status': 'blocked', 'reason': 'shared-lock-unbound',
                'sha': sha, 'task': 'go-suite', 'test_executed': False,
            })
        proc = subprocess.run([sys.executable, script, '--lock', str(self.fake_lock)],
                              input=request(), capture_output=True, timeout=5)
        self.assertEqual(proc.returncode, 2)
        self.assertNotIn(str(self.fake_lock).encode(), proc.stdout + proc.stderr)

    def test_missing_lock_blocks_without_creating_one(self):
        self.fake_lock.unlink()
        result = preflight(request(), Binding(self.lease, None))
        self.assertEqual((result[0], result[1]['reason']), (3, 'shared-lock-unavailable'))
        self.assertFalse(self.fake_lock.exists())

    def test_mismatch_dirty_and_missing_isolation_block(self):
        for proof in (None, Isolation(CANDIDATE, True, True),
                      Isolation(BASE, False, True), Isolation(BASE, True, False)):
            with self.subTest(proof=proof):
                status, report = preflight(request(), Binding(self.lease, lambda _: proof))
                self.assertEqual((status, report['reason']), (3, 'isolation-unverified'))
                with self.lease():  # Every refusal releases the lease.
                    pass

    def test_go_suite_requires_readonly_verified_fixture_and_private_copy(self):
        for flags in ((False, False), (True, False), (False, True), (True, True)):
            with self.subTest(flags=flags):
                proof = Isolation(BASE, True, True, *flags)
                code, report = preflight(request(task='go-suite'), Binding(self.lease, lambda _: proof))
                self.assertEqual(code, 0 if all(flags) else 3)
                self.assertEqual(report['reason'], 'checks-only' if all(flags) else 'fixture-unverified')
                self.assertFalse(report['test_executed'])

    def test_second_job_blocks_while_first_holds_lock_then_passes_after_release(self):
        proof = Isolation(BASE, True, True)
        second = Binding(self.lease, lambda _: proof)
        observed = []

        def first_verify(job):
            observed.append(preflight(request(), second))
            return proof

        code, first = preflight(request(), Binding(self.lease, first_verify))
        self.assertEqual((code, first['status']), (0, 'preflight-ok'))
        self.assertEqual((observed[0][0], observed[0][1]['reason']), (3, 'shared-lock-busy'))
        self.assertEqual(preflight(request(), second)[0], 0)

    def test_cross_process_lease_excludes_other_job_until_holder_exits(self):
        child_code = """import fcntl, sys
with open(sys.argv[1], 'rb') as fd:
    fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    print('held', flush=True)
    sys.stdin.buffer.read(1)
"""
        for interrupt in (False, True):
            with self.subTest(interrupt=interrupt):
                with subprocess.Popen([sys.executable, '-c', child_code, str(self.fake_lock)],
                                      stdin=subprocess.PIPE, stdout=subprocess.PIPE) as child:
                    try:
                        self.assertTrue(select.select([child.stdout], [], [], 5)[0])
                        self.assertEqual(child.stdout.readline(), b'held\n')
                        verified = []
                        binding = Binding(self.lease, verified.append)
                        code, report = preflight(request(), binding)
                        self.assertEqual((code, report['reason']), (3, 'shared-lock-busy'))
                        self.assertEqual(verified, [])
                        if interrupt:
                            child.terminate()
                        else:
                            child.stdin.close()
                        code = child.wait(timeout=5)
                        if interrupt:
                            self.assertLess(code, 0)
                        else:
                            self.assertEqual(code, 0)
                        binding = Binding(self.lease, lambda _: Isolation(BASE, True, True))
                        self.assertEqual(preflight(request(), binding)[0], 0)
                    finally:
                        if child.poll() is None:
                            child.kill()
                            child.wait(timeout=5)

    def test_release_error_does_not_count_as_preflight_ok(self):
        @contextlib.contextmanager
        def bad_release():
            with self.lease():
                yield
            raise BlockingIOError(str(self.fake_lock))

        code, report = preflight(request(), Binding(bad_release, lambda _: Isolation(BASE, True, True)))
        self.assertEqual((code, report['reason']), (3, 'shared-lock-unavailable'))
        self.assertNotIn(str(self.fake_lock), json.dumps(report))

        def broken_probe(_):
            raise PermissionError(str(self.fake_lock))

        status, report = preflight(request(), Binding(self.lease, broken_probe))
        self.assertEqual((status, report['reason']), (3, 'isolation-unverified'))
        self.assertNotIn(str(self.fake_lock), json.dumps(report))
        with self.lease():
            pass


if __name__ == '__main__':
    unittest.main()
