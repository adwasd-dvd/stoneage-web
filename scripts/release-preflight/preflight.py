"""Offline draft transcript checker; never an authorization or an executor."""
import json
import re
import sys

VERSION = 'release-preflight-draft-2'
MAX_BYTES = 16384
MAX_LINE_AGE = 10
TARGETS = ('7640', '5150')
REQUEST = {'target', 'batch', 'sha', 'artifact_sha256'}
BUILD = {'sha', 'artifact_sha256', 'config_sha256'}
PREPARE = set('exact_head_review qa full_suite skips_reviewed isolated_artifact '
              'config_data_compatible backup_readback rollback_ready'.split())
GATE = set('authorization coordination risk_gate preparation_rechecked latest_head '
           'manifest expected_lines inventory_ref lines line_status_ref login_protection'.split())
RUN = {'process', 'health', 'external', 'save_progress', 'batch_ledger'}
NEXT = {
    'request-only': ('prepared', 'rejected'),
    'prepared': ('checked-not-switched', 'rejected', 'switch-pending-verification', 'outcome-unknown'),
    'checked-not-switched': ('rejected', 'switch-pending-verification', 'outcome-unknown'),
    'switch-pending-verification': ('externally-verified', 'rolled-back',
                                    'rollback-unverified', 'outcome-unknown'),
    'outcome-unknown': ('rollback-unverified', 'externally-verified', 'rolled-back'),
    'rollback-unverified': ('externally-verified', 'rolled-back'),
}


def require(condition):
    if not condition:
        raise ValueError('invalid-contract')


def exact(value, keys):
    require(isinstance(value, dict) and value.keys() == keys)


def matches(pattern, value):
    return isinstance(value, str) and re.fullmatch(pattern, value) is not None


def sha(value):
    require(matches(r'[0-9a-f]{40}', value))


def digest(value):
    require(matches(r'[0-9a-f]{64}', value))


def ref(value):
    require(matches(r'[a-z][a-z0-9-]{0,63}', value))


def timestamp(value):
    return type(value) is int and 0 < value < 10**10


def count(value):
    return type(value) is int and 0 <= value < 10**9


def request(value):
    exact(value, REQUEST)
    require(value['target'] in TARGETS)
    require(matches(r'[a-z0-9][a-z0-9-]{0,31}', value['batch']))
    sha(value['sha'])
    digest(value['artifact_sha256'])


def build(value):
    exact(value, BUILD)
    sha(value['sha'])
    for key in BUILD - {'sha'}:
        digest(value[key])


def evidence(value, fields):
    exact(value, fields)
    for item in value.values():
        ref(item)
    require(len(set(value.values())) == len(fields))


def decision(value, outcomes):
    if value is None:
        return None
    exact(value, {'result', 'ref'})
    ref(value['ref'])
    require(value['result'] in outcomes)
    return value['result']


def binding(value):
    if value is None:
        return None
    exact(value, {'request', 'ref'})
    request(value['request'])
    ref(value['ref'])
    return value['request']


def check_lines(facts, at):
    expected, samples, inventory = (facts[k] for k in ('expected_lines', 'lines', 'inventory_ref'))
    if inventory is not None:
        ref(inventory)
    status = facts['line_status_ref']
    if status is not None:
        ref(status)
    if expected is not None:
        require(isinstance(expected, list) and len(expected) <= 32)
        require(all(matches(r'L[1-9][0-9]{0,2}', line) for line in expected))
    if samples is not None:
        require(isinstance(samples, dict) and len(samples) <= 32)
        for line, sample in samples.items():
            require(matches(r'L[1-9][0-9]{0,2}', line))
            exact(sample, {'at', 'humans'})
            require(sample['at'] is None or timestamp(sample['at']))
            require(sample['humans'] is None or count(sample['humans']))
    if inventory is None or status is None or not expected or samples is None:
        return False
    return (len(set(expected)) == len(expected) and set(expected) == samples.keys()
            and all(s['at'] is not None and 0 <= at - s['at'] <= MAX_LINE_AGE
                    and s['humans'] == 0 for s in samples.values()))


def check_preview(facts, req, at):
    frozen, observed = facts['preview_manifest'], facts['preview']
    preview_req = binding(frozen)
    if observed is None:
        return False
    exact(observed, {'request', 'at', 'evidence'})
    run = observed['request']
    request(run)
    require(timestamp(observed['at']))
    proofs = observed['evidence']
    exact(proofs, {'process', 'health', 'external', 'experience'})
    outcomes = [decision(item, ('met', 'not-met')) for item in proofs.values()]
    refs = {item['ref'] for item in proofs.values() if item is not None}
    return (preview_req is not None and run == preview_req and run['target'] == '7640'
            and run['batch'] == req['batch'] and run['sha'] == req['sha']
            and observed['at'] <= at and all(outcome == 'met' for outcome in outcomes)
            and len(refs) == len(proofs) and frozen['ref'] not in refs)


def gate(facts, req, at, prepared, switched=False):
    keys = GATE | ({'preview', 'preview_manifest'} if req['target'] == '5150' else set())
    exact(facts, keys | ({'switch_ref'} if switched else set()))
    if switched:
        ref(facts['switch_ref'])
    auth = decision(facts['authorization'], ('authorized', 'denied'))
    coord = decision(facts['coordination'], ('clear', 'busy', 'batch-conflict', 'frozen'))
    risk = decision(facts['risk_gate'], ('routine', 'approved', 'denied'))
    prep = decision(facts['preparation_rechecked'], ('met', 'not-met'))
    head = facts['latest_head']
    if head is not None:
        exact(head, {'sha', 'ref'})
        sha(head['sha'])
        ref(head['ref'])
    manifest = binding(facts['manifest'])
    lines_ok = check_lines(facts, at)
    login = facts['login_protection']
    if login is not None:
        exact(login, {'held', 'sessions', 'ref'})
        require(login['held'] in ('held', 'not-held'))
        require(login['sessions'] is None or count(login['sessions']))
        ref(login['ref'])
    preview_ok = req['target'] == '7640' or check_preview(facts, req, at)
    # Deterministic priority when multiple facts fail; not a claim of external authenticity.
    if auth == 'denied' or risk == 'denied':
        return 'unauthorized'
    if coord in ('busy', 'batch-conflict', 'frozen'):
        return 'attempt-conflict'
    if ((head is not None and head['sha'] != req['sha']) or
            (manifest is not None and manifest['sha'] != req['sha'])):
        return 'wrong-head'
    if manifest is not None and manifest != req:
        return 'manifest-mismatch'
    if not lines_ok or (login is not None and (login['held'] != 'held' or login['sessions'] != 0)):
        return 'line-unsafe'
    if not preview_ok:
        return 'preview-unverified'
    if (prepared is None or manifest is None or head is None or auth is None or
            coord is None or risk is None or prep != 'met' or login is None):
        return 'missing-evidence'
    return None


def preparation(proof):
    exact(proof, {'evidence', 'tests', 'config_sha256', 'rollback'})
    evidence(proof['evidence'], PREPARE)
    exact(proof['tests'], {'completed', 'failed', 'skipped'})
    tests = proof['tests']
    require(all(count(n) for n in tests.values()))
    require(tests['completed'] > tests['skipped'] and tests['failed'] == 0)
    digest(proof['config_sha256'])
    build(proof['rollback'])


def verify_run(stage, proof, req, prepared):
    exact(proof, {'running', 'evidence', 'switch_count'})
    build(proof['running'])
    require(type(proof['switch_count']) is int and proof['switch_count'] == 1)
    evidence(proof['evidence'], RUN)
    expected = (prepared['rollback'] if stage == 'rolled-back' else
                {'sha': req['sha'], 'artifact_sha256': req['artifact_sha256'],
                 'config_sha256': prepared['config_sha256']})
    require(proof['running'] == expected)


def validate(doc):
    exact(doc, {'version', 'request', 'receipts'})
    require(doc['version'] == VERSION)
    req, receipts = doc['request'], doc['receipts']
    request(req)
    require(isinstance(receipts, list) and len(receipts) <= 8)
    state, last_at, switch_count = 'request-only', 0, 0
    prepared, frozen, reconciled, reason = None, False, None, None
    for receipt in receipts:
        exact(receipt, {'request', 'stage', 'at', 'proof'})
        stage, at, proof = (receipt[k] for k in ('stage', 'at', 'proof'))
        require(receipt['request'] == req and timestamp(at) and at >= last_at)
        if stage == 'freeze-released':
            require(frozen and reconciled is not None and state in ('externally-verified', 'rolled-back'))
            exact(proof, {'reconciliation_ref', 'reviews'})
            require(proof['reconciliation_ref'] == reconciled['batch_ledger'])
            evidence(proof['reviews'], {'publisher', 'pm'})
            require(not set(reconciled.values()).intersection(proof['reviews'].values()))
            frozen = False
        else:
            require(stage in NEXT.get(state, ()))
            if stage == 'prepared':
                preparation(proof)
                prepared = proof
            elif stage == 'rejected':
                exact(proof, {'facts', 'reason', 'no_switch_ref'})
                ref(proof['no_switch_ref'])
                reason = gate(proof['facts'], req, at, prepared)
                require(reason is not None and proof['reason'] == reason)
            elif stage in ('checked-not-switched', 'switch-pending-verification'):
                is_switch = stage == 'switch-pending-verification'
                require(gate(proof, req, at, prepared, switched=is_switch) is None)
                switch_count = int(is_switch)
            elif stage in ('outcome-unknown', 'rollback-unverified'):
                exact(proof, {'incident_ref'})
                ref(proof['incident_ref'])
                frozen = True
                if stage == 'outcome-unknown' and switch_count == 0:
                    switch_count = None
            else:
                verify_run(stage, proof, req, prepared)
                switch_count = proof['switch_count']
                if frozen:
                    reconciled = proof['evidence']
        state, last_at = stage, at
    return {'claimed_stage': state, 'reason': reason, 'recorded_switch_count': switch_count,
            'frozen_targets': list(TARGETS) if frozen else []}


def strict_object(pairs):
    obj = dict(pairs)
    require(len(obj) == len(pairs))
    return obj


def main():
    result = {'mode': 'offline', 'release_authorized': False}
    try:
        require(len(sys.argv) == 1)
        data = sys.stdin.buffer.read(MAX_BYTES + 1)
        require(len(data) <= MAX_BYTES)
        doc = json.loads(data.decode('utf-8'), object_pairs_hook=strict_object,
                         parse_constant=lambda _: require(False))
        result.update(contract='consistent', **validate(doc))
    except (ValueError, RecursionError):
        print(json.dumps(dict(result, contract='invalid')))
        return 2
    print(json.dumps(result))
    return 0


if __name__ == '__main__':
    sys.exit(main())
