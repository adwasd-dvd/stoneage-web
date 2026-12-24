"""#2700 offline request/lease preflight; never starts a runner or executes a test."""
from collections.abc import Callable
from dataclasses import dataclass
import json
import sys
from typing import ContextManager

MAX_REQUEST = 512
# #2700 baseline and #2699 candidate, not branch names, aliases or caller policy.
APPROVED_SHAS = frozenset({
    '336a53e007c487f22d809f032e4efbafb7120007',
    'a216ad41b8f43846a8957263dfce092095ab434e',
})
TASKS = frozenset({'lock-probe', 'go-suite'})


@dataclass(frozen=True)
class Job:
    sha: str
    task: str


@dataclass(frozen=True)
class Isolation:
    """Attestation from the trusted executor, never deserialized from request data."""
    checked_sha: str
    clean: bool
    isolated: bool
    verified_readonly_fixture: bool = False
    private_writable_copy: bool = False


@dataclass(frozen=True)
class Binding:
    # A fresh, non-blocking lease of the existing project lock using its protocol.
    # The executor owns both callbacks. Do not construct either from request data.
    lease: Callable[[], ContextManager[None]]
    verify: Callable[[Job], Isolation | None] | None


def _unique(pairs):
    obj = {}
    for key, value in pairs:
        if key in obj:
            raise ValueError('duplicate request key')
        obj[key] = value
    return obj


def _parse(raw: bytes) -> Job | None:
    if len(raw) > MAX_REQUEST:
        return None
    try:
        obj = json.loads(raw.decode('utf-8'), object_pairs_hook=_unique)
    except (ValueError, RecursionError):
        return None
    if type(obj) is not dict or set(obj) != {'sha', 'task'}:
        return None
    sha, task = obj['sha'], obj['task']
    if type(sha) is not str or sha not in APPROVED_SHAS or type(task) is not str or task not in TASKS:
        return None
    return Job(sha, task)


def _result(code, status, reason, job=None):
    report = {'status': status, 'reason': reason, 'test_executed': False}
    if job is not None:
        report.update(sha=job.sha, task=job.task)
    return code, report


def preflight(raw: bytes, binding: Binding | None = None):
    job = _parse(raw)
    if job is None:
        return _result(2, 'rejected', 'invalid-request')
    if binding is None:
        return _result(3, 'blocked', 'shared-lock-unbound', job)

    def blocked(reason):
        return _result(3, 'blocked', reason, job)

    # Not a reservation or permission to run later: verification and release
    # here only cover this no-load probe. A future runner must hold its own lease.
    acquired = False
    try:
        with binding.lease():
            acquired = True
            try:
                proof = binding.verify(job) if binding.verify is not None else None
            except Exception:
                return blocked('isolation-unverified')
            if (not isinstance(proof, Isolation) or proof.checked_sha != job.sha
                    or proof.clean is not True or proof.isolated is not True):
                return blocked('isolation-unverified')
            if job.task == 'go-suite' and (proof.verified_readonly_fixture is not True
                                           or proof.private_writable_copy is not True):
                return blocked('fixture-unverified')
    except BlockingIOError:
        return blocked('shared-lock-unavailable' if acquired else 'shared-lock-busy')
    except Exception:
        return blocked('shared-lock-unavailable')
    return _result(0, 'preflight-ok', 'checks-only', job)


def main() -> int:
    if len(sys.argv) != 1:
        code, report = _result(2, 'rejected', 'invalid-request')
    else:
        code, report = preflight(sys.stdin.buffer.read(MAX_REQUEST + 1))
    print(json.dumps(report, sort_keys=True))
    return code


if __name__ == '__main__':
    raise SystemExit(main())
