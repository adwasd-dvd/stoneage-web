"""Offline draft transcript checker; never an authorization or an executor."""
import json
import re
import sys

VERSION = 'release-preflight-draft-1'
MAX_BYTES = 16384
MAX_LINE_AGE = 30  # Synthetic policy only; not negotiated with the operator.
REQUEST = {'target', 'batch', 'sha', 'artifact_sha256'}
PREPARE = set('exact_head_review qa full_suite_zero_failures skips_reviewed '
              'isolated_artifact config_data_compatible backup_readback rollback_ready'.split())
GATE = set('publisher_authorized release_list_approved risk_gate '
           'exclusive_attempt no_unresolved_attempt preparation_rechecked'.split())
ROLLBACK = {'previous_program', 'previous_config', 'progress_preserved', 'health', 'external'}
REASONS = ('missing-evidence', 'unauthorized', 'wrong-head', 'preview-unverified',
           'line-unsafe', 'attempt-conflict')
NEXT = {
    'request-only': ('prepared', 'rejected'),
    'prepared': ('rejected', 'switch-pending-verification', 'outcome-unknown'),
    'switch-pending-verification': ('externally-verified', 'rolled-back',
                                    'rollback-unverified', 'outcome-unknown'),
    'outcome-unknown': ('rollback-unverified', 'rolled-back'),
    'rollback-unverified': ('rolled-back',),
}


def require(condition):
    if not condition:
        raise ValueError('invalid-contract')


def exact(value, keys):
    require(isinstance(value, dict) and value.keys() == keys)


def matches(pattern, value):
    return isinstance(value, str) and re.fullmatch(pattern, value) is not None


def timestamp(value):
    return type(value) is int and 0 < value < 10**10


def request(value):
    exact(value, REQUEST)
    require(value['target'] in ('7640', '5150'))
    require(matches(r'[a-z0-9][a-z0-9-]{0,31}', value['batch']))
    require(matches(r'[0-9a-f]{40}', value['sha']))
    require(matches(r'[0-9a-f]{64}', value['artifact_sha256']))


def check_lines(proof, at):
    expected, lines = proof['expected_lines'], proof['lines']
    require(isinstance(expected, list) and 0 < len(expected) <= 32)
    require(all(matches(r'L[1-9][0-9]{0,2}', line) for line in expected))
    require(len(set(expected)) == len(expected))
    exact(lines, set(expected))
    for sample in lines.values():
        exact(sample, {'at', 'humans'})
        require(timestamp(sample['at']) and 0 <= at - sample['at'] <= MAX_LINE_AGE)
        require(type(sample['humans']) is int and sample['humans'] == 0)


def check_proof(stage, proof, req, at):
    if stage == 'prepared':
        exact(proof, PREPARE)
        require(all(value is True for value in proof.values()))
    elif stage == 'rejected':
        exact(proof, {'reason'})
        require(proof['reason'] in REASONS)
    elif stage == 'switch-pending-verification':
        keys = GATE | {'ai_game_sha', 'expected_lines', 'lines'}
        exact(proof, keys | ({'preview'} if req['target'] == '5150' else set()))
        require(all(proof[key] is True for key in GATE))
        require(proof['ai_game_sha'] == req['sha'])
        check_lines(proof, at)
        if req['target'] == '5150':
            preview = proof['preview']
            exact(preview, {'batch', 'sha', 'health_and_experience_verified'})
            require(preview['batch'] == req['batch'] and preview['sha'] == req['sha'])
            require(preview['health_and_experience_verified'] is True)
    elif stage == 'externally-verified':
        exact(proof, {'running_sha', 'running_artifact_sha256', 'health', 'external'})
        require(proof['running_sha'] == req['sha'])
        require(proof['running_artifact_sha256'] == req['artifact_sha256'])
        require(proof['health'] is True and proof['external'] is True)
    elif stage == 'rolled-back':
        exact(proof, ROLLBACK)
        require(all(value is True for value in proof.values()))
    else:
        exact(proof, set())  # Unknown outcomes have no positive evidence.


def validate(doc):
    exact(doc, {'version', 'request', 'receipts'})
    require(doc['version'] == VERSION)
    req, receipts = doc['request'], doc['receipts']
    request(req)
    require(isinstance(receipts, list) and len(receipts) <= 5)
    state, last_at = 'request-only', 0
    for receipt in receipts:
        exact(receipt, {'request', 'stage', 'at', 'proof'})
        stage, at = receipt['stage'], receipt['at']
        require(receipt['request'] == req and stage in NEXT.get(state, ()))
        require(timestamp(at) and at >= last_at)
        check_proof(stage, receipt['proof'], req, at)
        state, last_at = stage, at
    return state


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
        result.update(contract='consistent', claimed_stage=validate(doc))
    except (ValueError, RecursionError):
        print(json.dumps(dict(result, contract='invalid')))
        return 2
    print(json.dumps(result))
    return 0


if __name__ == '__main__':
    sys.exit(main())
