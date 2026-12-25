"""Synthetic #2705 ledger only. No entry point, external adapter or real action."""
import re
import sqlite3
from contextlib import closing, contextmanager
from dataclasses import dataclass
from enum import Enum
from pathlib import Path
from tempfile import TemporaryDirectory


class Refusal(Exception):
    """Fixed synthetic reason; never a receipt proving zero switches."""


class Interrupted(Exception):
    """Test cut point; the caller must query the original request."""


class Role(Enum):
    PUBLISHER = 'fake-publisher'
    OBSERVER = 'fake-observer'


class Scenario(Enum):
    HEALTHY = ('verified', 1)
    ZERO = ('zero-verified', 0)
    ROLLED_BACK = ('rolled-back', 1)
    CUT_BEFORE_EFFECT = ('before-effect', None)
    CUT_AFTER_EFFECT = ('after-effect', None)
    CUT_AFTER_RECEIPT = ('after-receipt', 1)


class Evidence(Enum):
    RECOVER_ZERO = ('reconciled-zero', {'intent'}, 0)
    RECOVER_ROLLBACK = ('reconciled-rollback', {'intent'}, 1)
    Y04 = ('rollback-health-withdrawn', {'rolled-back', 'reconciled-rollback'}, None)
    Y05_HEALTH = ('verification-withdrawn', {'verified'}, None)
    Y05_ZERO = ('zero-disputed', {'zero-verified', 'reconciled-zero'}, None)


@dataclass(frozen=True)
class Request:
    target: str
    batch: str
    sha: str
    artifact_sha256: str

    def key(self):
        values = (self.target, self.batch, self.sha, self.artifact_sha256)
        patterns = (r'7640|5150', r'[A-Za-z0-9][A-Za-z0-9_.-]{0,63}', r'[a-f0-9]{40}', r'[a-f0-9]{64}')
        if not all(type(v) is str and re.fullmatch(p, v) for v, p in zip(values, patterns)):
            raise Refusal('invalid')
        return values


@dataclass(frozen=True)
class FakePolicy:
    max_seconds: int | None = None
    window: tuple[str, int, int] | None = None
    preview_artifact: str | None = None

    def bounds(self, batch, now):
        if (type(self.max_seconds) is not int or self.max_seconds <= 0
                or type(self.window) is not tuple or len(self.window) != 3):
            raise Refusal('missing-evidence')
        bound_batch, start, end = self.window
        if bound_batch != batch or not (_time(start) and _time(end) and 0 < end - start <= self.max_seconds):
            raise Refusal('missing-evidence')
        if not start <= now <= end:
            raise Refusal('missing-evidence')
        return start, end


def _time(t):
    return type(t) is int and 0 <= t <= 2**63 - 1


@dataclass(frozen=True)
class Entry:
    seq: int
    kind: str
    at: int
    switches: int | None
    source: int | None
    evidence_ref: str | None

    @property
    def destination(self):
        return _DESTINATION.get(self.kind)


@dataclass(frozen=True)
class View:
    receipt: Entry
    history: tuple[Entry, ...]
    frozen: bool
    health_withdrawn: bool
    current_switches: int | None
    replay: bool
    current_destination: str | None
    observed_switches: int | None
    observed_destination: str | None
    observation_verified: bool | None


_FINAL = ('verified', 'zero-verified', 'rolled-back')
_RECOVERY = ('reconciled-zero', 'reconciled-rollback')
_CONFLICT = 'reconciliation-conflict'
_CORRECTIONS = ('rollback-health-withdrawn', 'verification-withdrawn', 'zero-disputed', _CONFLICT)
_DESTINATION = {
    'verified': 'candidate',
    'zero-verified': 'unchanged',
    'rolled-back': 'rollback',
    'reconciled-zero': 'unchanged',
    'reconciled-rollback': 'rollback',
}

_SCHEMA = '''
CREATE TABLE attempt (id INTEGER PRIMARY KEY, target TEXT, batch TEXT, sha TEXT, artifact TEXT,
                      start INTEGER, end INTEGER, UNIQUE(target,batch));
CREATE TABLE event (seq INTEGER PRIMARY KEY, attempt INTEGER NOT NULL REFERENCES attempt(id),
                    kind TEXT NOT NULL, at INTEGER NOT NULL, switches INTEGER,
                    source INTEGER REFERENCES event(seq), evidence_ref TEXT UNIQUE);
CREATE INDEX event_attempt ON event(attempt);
'''


@contextmanager
def sandbox():
    """Only supported storage: a new disposable directory, shared by local test workers."""
    with TemporaryDirectory(prefix='release-runner-fixture-') as root:
        box = _Sandbox(Path(root) / 'fixture.sqlite3')
        with closing(sqlite3.connect(box.database)) as db:
            db.executescript(_SCHEMA)
        yield box


@dataclass(frozen=True)
class _Sandbox:
    database: Path

    def session(self, *, enabled=False, role=None, now=None, policy=FakePolicy()):
        return _Session(self.database, enabled, role, now, policy)


@dataclass(frozen=True)
class _Session:
    database: Path
    enabled: bool
    role: Role | None
    now: int | None
    policy: FakePolicy | None

    def _gate(self, *roles):
        if self.enabled is not True:
            raise Refusal('disabled')
        if self.role not in roles:
            raise Refusal('unauthorized')

    @contextmanager
    def _tx(self, write=False):
        try:
            with closing(sqlite3.connect(self.database.as_uri() + '?mode=rw', uri=True)) as db, db:
                db.execute('PRAGMA foreign_keys=ON')
                db.execute('PRAGMA synchronous=FULL')
                db.execute('BEGIN IMMEDIATE' if write else 'BEGIN')
                yield db
        except sqlite3.Error:
            raise Refusal('ledger-unavailable') from None

    def _find(self, db, key):
        row = db.execute('SELECT id, sha, artifact FROM attempt WHERE target=? AND batch=?', key[:2]).fetchone()
        if row and row[1:] != key[2:]:
            raise Refusal('attempt-conflict')
        return row[0] if row else None

    def _events(self, db, job):
        rows = db.execute('SELECT seq, kind, at, switches, source, evidence_ref FROM event '
                          "WHERE attempt=? AND kind<>'fake-effect' ORDER BY seq", (job,))
        return tuple(Entry(*r) for r in rows)

    def _append(self, db, job, kind, switches=None, source=None, ref=None):
        db.execute('INSERT INTO event(attempt, kind, at, switches, source, evidence_ref) VALUES (?,?,?,?,?,?)',
                   (job, kind, self.now, switches, source, ref))

    def _frozen(self, db, ignore_job=None):
        # Even a matching late receipt does not independently verify an observation or thaw.
        return db.execute('SELECT 1 FROM attempt a WHERE '
                          'EXISTS (SELECT 1 FROM event e WHERE e.attempt=a.id AND e.kind IN (?,?,?,?,?,?)) '
                          'OR (a.id<>? AND NOT EXISTS (SELECT 1 FROM event e WHERE e.attempt=a.id '
                          'AND e.kind IN (?,?,?))) LIMIT 1',
                          (*_CORRECTIONS, *_RECOVERY, ignore_job or 0, *_FINAL)).fetchone() is not None

    def _view(self, db, job, replay=False):
        history = self._events(db, job)
        receipt = next((e for e in history if e.kind in _FINAL), history[0])
        withdrawn = any(e.kind in _CORRECTIONS for e in history)
        observation = next((e for e in history if e.kind in _RECOVERY), None)
        return View(
            receipt=receipt, history=history, frozen=self._frozen(db), health_withdrawn=withdrawn,
            current_switches=None if withdrawn else receipt.switches, replay=replay,
            current_destination=None if withdrawn else receipt.destination,
            observed_switches=observation.switches if observation else None,
            observed_destination=observation.destination if observation else None,
            observation_verified=False if observation else None,
        )

    def query(self, request):
        self._gate(Role.PUBLISHER, Role.OBSERVER)
        with self._tx() as db:
            job = self._find(db, request.key())
            return self._view(db, job) if job else None

    def publish(self, request, scenario=Scenario.HEALTHY):
        self._gate(Role.PUBLISHER)
        key = request.key()
        with self._tx(write=True) as db:
            job = self._find(db, key)
            if job:
                return self._view(db, job, replay=True)
            if not isinstance(self.policy, FakePolicy):
                raise Refusal('missing-evidence')
            if self._frozen(db):
                raise Refusal('attempt-conflict')
            if not _time(self.now) or not isinstance(scenario, Scenario):
                raise Refusal('missing-evidence')
            start, end = self.policy.bounds(request.batch, self.now)
            if db.execute('SELECT 1 FROM attempt WHERE batch=? AND (start<>? OR end<>?)',
                          (request.batch, start, end)).fetchone():
                raise Refusal('attempt-conflict')
            if request.target == '5150' and not db.execute(
                "SELECT 1 FROM attempt a JOIN event e ON e.attempt=a.id WHERE a.target='7640' "
                "AND a.batch=? AND a.sha=? AND a.artifact=? AND e.kind='verified' AND e.at<=?",
                (request.batch, request.sha, self.policy.preview_artifact, self.now),
            ).fetchone():
                raise Refusal('preview-unverified')
            job = db.execute('INSERT INTO attempt(target,batch,sha,artifact,start,end) VALUES (?,?,?,?,?,?)',
                             (*key, start, end)).lastrowid
            self._append(db, job, 'intent')
        if scenario is Scenario.CUT_BEFORE_EFFECT:
            raise Interrupted()
        with self._tx(write=True) as db:
            self._still_open(db, job)
            if scenario is not Scenario.ZERO:
                self._append(db, job, 'fake-effect', 1)
        if scenario is Scenario.CUT_AFTER_EFFECT:
            raise Interrupted()
        with self._tx(write=True) as db:
            # Action phase already completed. Freeze controls admission, not preservation of facts.
            observation = next((e for e in self._events(db, job) if e.kind in _RECOVERY), None)
            kind, count = scenario.value
            if scenario is Scenario.CUT_AFTER_RECEIPT:
                kind = 'verified'
            self._append(db, job, kind, count)
            if observation and (observation.switches, observation.destination) != (count, _DESTINATION[kind]):
                self._append(db, job, _CONFLICT, source=observation.seq)
            result = self._view(db, job)
        if scenario is Scenario.CUT_AFTER_RECEIPT:
            raise Interrupted()
        return result

    def _still_open(self, db, job):
        if self._frozen(db, ignore_job=job) or any(e.kind in _RECOVERY for e in self._events(db, job)):
            raise Refusal('attempt-conflict')

    def observe(self, request, kind, source_seq, ref):
        """Append fake independent recovery/correction evidence, never execute or thaw."""
        self._gate(Role.OBSERVER)
        if (not isinstance(kind, Evidence) or type(source_seq) is not int or not _time(self.now)
                or type(ref) is not str or not re.fullmatch(r'fake-[a-z0-9-]{1,56}', ref)):
            raise Refusal('missing-evidence')
        event_kind, sources, count = kind.value
        with self._tx(write=True) as db:
            job = self._find(db, request.key())
            events = self._events(db, job) if job else ()
            if not events or not any(e.seq == source_seq and e.kind in sources for e in events):
                raise Refusal('missing-evidence')
            if event_kind in _RECOVERY and any(e.kind in (*_FINAL, *_RECOVERY) for e in events):
                raise Refusal('attempt-conflict')
            if self.now < max(e.at for e in events) or db.execute('SELECT 1 FROM event WHERE evidence_ref=?', (ref,)).fetchone():
                raise Refusal('missing-evidence')
            self._append(db, job, event_kind, count, source_seq, ref)
            return self._view(db, job)
