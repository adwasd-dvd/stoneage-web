"""Read-only view of the synthetic ledger; never a draft-6 or host receipt."""
from dataclasses import dataclass, field

from ledger import Refusal, Request, _Session


@dataclass(frozen=True)
class Readback:
    status: str
    reason: str | None = None
    original_kind: str | None = None
    switches: int | None = None
    destination: str | None = None
    frozen: bool | None = None
    withdrawn: bool = False
    has_unverified_observation: bool = False
    release_authorized: bool = field(default=False, init=False)


_REFUSALS = frozenset(('disabled', 'unauthorized', 'invalid', 'attempt-conflict'))
_RESULTS = {
    ('verified', 1, 'candidate'): 'synthetic-verified',
    ('zero-verified', 0, 'unchanged'): 'synthetic-zero',
    ('rolled-back', 1, 'rollback'): 'synthetic-rolled-back',
}


def read_receipt(session: _Session, request: Request) -> Readback:
    """Read an exact existing fixture request without publishing, correcting or thawing."""
    if type(session) is not _Session:
        return Readback('query-refused', 'disabled')
    if type(request) is not Request:
        return Readback('query-refused', 'invalid')
    try:
        view = session.query(request)
    except Refusal as exc:
        reason = str(exc)
        if reason in _REFUSALS:
            return Readback('query-refused', reason)
        return Readback('outcome-unknown', 'ledger-unavailable' if reason == 'ledger-unavailable'
                        else 'missing-evidence')
    if view is None:
        return Readback('not-found')
    kind = view.receipt.kind
    facts = kind, view.current_switches, view.current_destination
    status = None if view.health_withdrawn else _RESULTS.get(facts)
    return Readback(
        status or 'outcome-unknown',
        original_kind=kind,
        switches=view.current_switches if status else None,
        destination=view.current_destination if status else None,
        frozen=view.frozen,
        withdrawn=view.health_withdrawn,
        has_unverified_observation=view.observation_verified is False,
    )
