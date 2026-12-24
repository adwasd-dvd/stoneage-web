"""Offline draft transcript checker; never an authorization or an executor."""
import json
import re
import sys

VERSION = 'release-preflight-draft-6'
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
    'request-only': ('prepared', 'rejected', 'outcome-unknown'),
    'prepared': ('checked-not-switched', 'rejected', 'switch-pending-verification', 'outcome-unknown'),
    'checked-not-switched': ('rejected', 'switch-pending-verification', 'outcome-unknown'),
    'switch-pending-verification': ('externally-verified', 'rolled-back',
                                    'rollback-unverified', 'outcome-unknown'),
    'outcome-unknown': ('rollback-unverified', 'externally-verified', 'rolled-back',
                        'reconciled-not-switched', 'switch-anomaly'),
    'rollback-unverified': ('externally-verified', 'rolled-back', 'reconciled-not-switched', 'switch-anomaly'),
    'switch-anomaly': ('rolled-back', 'rollback-unverified'),
    'externally-verified': ('post-verification-fault',),
    'freeze-released': ('post-verification-fault',),
    'post-verification-fault': ('rolled-back', 'rollback-unverified', 'switch-anomaly'),
}
RESOLUTIONS = ('externally-verified', 'rolled-back', 'reconciled-not-switched')


def require(condition):
    if not condition:
        raise ValueError('invalid-contract')


def exact(value, keys, optional=()):
    require(isinstance(value, dict) and keys <= value.keys() <= keys.union(optional))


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


def check_lines(facts, at, last_at):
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
    order = facts.get('line_order')
    covered = []
    if order is not None:
        exact(order, {'lines', 'ref'})
        ref(order['ref'])
        covered = order['lines']
        require(isinstance(covered, list) and len(covered) <= 32)
        require(all(matches(r'L[1-9][0-9]{0,2}', line) for line in covered))
    if (inventory is None or status is None or not expected or samples is None
            or len(set(expected)) != len(expected) or set(expected) != samples.keys()):
        return 'line-unsafe'
    lower = max(last_at, at - MAX_LINE_AGE)
    if any(s['at'] is None or not lower <= s['at'] <= at or s['humans'] != 0 for s in samples.values()):
        return 'line-unsafe'
    tied = {line for line, sample in samples.items() if sample['at'] == last_at}
    if (bool(tied) != (order is not None) or len(covered) != len(tied) or set(covered) != tied):
        return 'missing-evidence'
    return None


def in_window(window, req, at):
    return window is not None and window['batch'] == req['batch'] and window['opened_at'] <= at <= window['closes_at']


def check_preview(facts, req, at, window):
    frozen, observed = facts['preview_manifest'], facts['preview']
    preview_req = binding(frozen)
    if observed is None:
        return False
    exact(observed, {'request', 'at', 'evidence', 'status'})
    run = observed['request']
    request(run)
    require(timestamp(observed['at']))
    proofs = observed['evidence']
    exact(proofs, {'process', 'health', 'external', 'experience'})
    outcomes = [decision(item, ('met', 'not-met')) for item in proofs.values()]
    refs = {item['ref'] for item in proofs.values() if item is not None}
    status = observed['status']
    current = False
    if status is not None:
        exact(status, {'at', 'result', 'ref'})
        require(timestamp(status['at']))
        ref(status['ref'])
        require(status['result'] in ('verified', 'fault', 'unresolved', 'rolled-back'))
        current = status['at'] == at and status['result'] == 'verified' and status['ref'] not in refs
        refs.add(status['ref'])
    formal_ref = facts['manifest']['ref'] if facts['manifest'] is not None else None
    return (preview_req is not None and run == preview_req and run['target'] == '7640'
            and run['batch'] == req['batch'] and run['sha'] == req['sha']
            and in_window(window, req, observed['at']) and observed['at'] <= at
            and all(outcome == 'met' for outcome in outcomes) and current
            and len(refs) == len(proofs) + 1 and frozen['ref'] not in refs
            and formal_ref != frozen['ref'] and formal_ref not in refs)


def reference_ids(value):
    """Yield evidence IDs, preserving duplicates, and skip association keys."""
    for key, item in value.items():
        if isinstance(item, str) and (key == 'ref' or key.endswith('_ref')):
            if key != 'reconciliation_ref':
                yield item
        elif isinstance(item, dict) and key not in ('request', 'lines'):
            if key in ('evidence', 'reviews'):
                yield from (v for v in item.values() if isinstance(v, str))
                yield from reference_ids({k: v for k, v in item.items() if isinstance(v, dict)})
            else:
                yield from reference_ids(item)


def record_refs(value):
    return set(reference_ids(value))


def distinct_from(new_refs, previous):
    require(not previous.intersection(new_refs))


def fixed_evidence(facts):
    """The allowlist contains only sealed facts; everything else is one-use."""
    for role in ('authorization', 'risk_gate', 'manifest', 'preview_manifest'):
        item = facts.get(role)
        if item is not None:
            yield item['ref'], (role, item)
    preview = facts.get('preview')
    if preview is not None:
        for role, item in preview['evidence'].items():
            if item is not None:
                yield item['ref'], ('preview.' + role, preview['request'], preview['at'], item)


def admit(facts, req, at, last_at, prepared, prepared_at, past, fixed_history, *, switched=False):
    reason = gate(facts, req, at, last_at, prepared, prepared_at, switched=switched)
    if reason is not None:
        return reason
    # Each receipt already binds the same four request fields. Nested sealed trial
    # proof also binds its own request and historical observation time.
    fixed = dict(fixed_evidence(facts))
    for evidence_id in past & record_refs(facts):
        if evidence_id not in fixed or fixed_history.get(evidence_id) != fixed[evidence_id]:
            return 'missing-evidence'
    fixed_history.update(fixed)
    return None


def gate(facts, req, at, last_at, prepared, prepared_at, switched=False):
    keys = GATE | ({'preview', 'preview_manifest'} if req['target'] == '5150' else set())
    exact(facts, keys | ({'switch_ref'} if switched else set()), optional={'line_order'})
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
    line_reason = check_lines(facts, at, last_at)
    login = facts['login_protection']
    if login is not None:
        exact(login, {'held', 'sessions', 'ref'})
        require(login['held'] in ('held', 'not-held'))
        require(login['sessions'] is None or count(login['sessions']))
        ref(login['ref'])
    window = prepared['window'] if prepared is not None else None
    preview_ok = req['target'] == '7640' or check_preview(facts, req, at, window)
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
    if line_reason == 'line-unsafe' or (login is not None and (login['held'] != 'held' or login['sessions'] != 0)):
        return 'line-unsafe'
    if not in_window(window, req, at) or not in_window(window, req, prepared_at):
        return 'missing-evidence'
    if not preview_ok:
        return 'preview-unverified'
    references = list(reference_ids(facts))
    if line_reason == 'missing-evidence' or len(set(references)) != len(references):
        return 'missing-evidence'
    if (prepared is None or manifest is None or head is None or auth is None or
            coord is None or risk is None or prep != 'met' or login is None):
        return 'missing-evidence'
    return None


def preparation(proof, req):
    exact(proof, {'evidence', 'tests', 'config_sha256', 'rollback', 'window'})
    evidence(proof['evidence'], PREPARE)
    exact(proof['tests'], {'completed', 'failed', 'skipped'})
    tests = proof['tests']
    require(all(count(n) for n in tests.values()))
    require(tests['completed'] > tests['skipped'] and tests['failed'] == 0)
    digest(proof['config_sha256'])
    build(proof['rollback'])
    require(proof['rollback']['artifact_sha256'] != req['artifact_sha256'])
    window = proof['window']
    if window is not None:
        exact(window, {'batch', 'opened_at', 'closes_at', 'ref'})
        require(matches(r'[a-z0-9][a-z0-9-]{0,31}', window['batch']))
        require(timestamp(window['opened_at']) and timestamp(window['closes_at']))
        require(window['opened_at'] <= window['closes_at'])
        ref(window['ref'])
        distinct_from([window['ref']], set(proof['evidence'].values()))


def switch_observation(proof, at):
    n, when = proof['switch_count'], proof['switched_at']
    require(count(n))
    require(timestamp(when) and when <= at if n == 1 else when is None)
    return n, when


def sealed_previous(value, req, at, existing_refs):
    """A pre-incident observation is a recovery baseline only, never preparation."""
    exact(value, {'target', 'batch', 'sealed_at', 'ref', 'build'})
    require(value['target'] == req['target'] and value['batch'] == req['batch'])
    require(timestamp(value['sealed_at']) and value['sealed_at'] < at)
    ref(value['ref'])
    distinct_from([value['ref']], existing_refs)
    build(value['build'])
    require(value['build']['artifact_sha256'] != req['artifact_sha256'])
    return value['build']


def verify_run(stage, proof, req, prepared, previous, at, past):
    zero = stage == 'reconciled-not-switched'
    exact(proof, {'running', 'evidence', 'switch_count', 'switched_at'} | ({'no_switch_ref'} if zero else set()))
    build(proof['running'])
    n, when = switch_observation(proof, at)
    require(n == 0 if zero else n >= 1)
    evidence(proof['evidence'], RUN)
    new_refs = set(proof['evidence'].values())
    if zero:
        ref(proof['no_switch_ref'])
        distinct_from([proof['no_switch_ref']], new_refs)
        new_refs.add(proof['no_switch_ref'])
    distinct_from(new_refs, past)
    if zero or stage == 'rolled-back':
        require(previous is not None)
        expected = previous
    else:
        require(prepared is not None)
        expected = {'sha': req['sha'], 'artifact_sha256': req['artifact_sha256'],
                    'config_sha256': prepared['config_sha256']}
    require(proof['running'] == expected)
    return n, when


def validate(doc):
    exact(doc, {'version', 'request', 'receipts'})
    require(doc['version'] == VERSION)
    req, receipts = doc['request'], doc['receipts']
    request(req)
    require(isinstance(receipts, list) and len(receipts) <= 16)
    state, last_at, switch_count = 'request-only', 0, 0
    prepared = prepared_at = previous = reconciled = reason = resolution = None
    admission_reason = admission_at = observed_at = None
    admission = 'not-applicable'
    frozen = anomaly = late_fault = False
    past, fixed_history = set(), {}
    for receipt in receipts:
        exact(receipt, {'request', 'stage', 'at', 'proof'})
        stage, at, proof = (receipt[k] for k in ('stage', 'at', 'proof'))
        require(receipt['request'] == req and timestamp(at) and at >= last_at)
        if stage == 'freeze-released':
            require(frozen and not anomaly and state in RESOLUTIONS and reconciled is not None)
            exact(proof, {'reconciliation_ref', 'reviews'})
            require(proof['reconciliation_ref'] == reconciled)
            evidence(proof['reviews'], {'publisher', 'pm'})
            distinct_from(proof['reviews'].values(), past)
            frozen = False
        else:
            require(stage in NEXT.get(state, ()))
            if stage == 'prepared':
                preparation(proof, req)
                prepared, prepared_at = proof, at
                previous = proof['rollback']
            elif stage == 'rejected':
                exact(proof, {'facts', 'reason', 'no_switch_ref'})
                ref(proof['no_switch_ref'])
                reason = admit(proof['facts'], req, at, last_at, prepared, prepared_at, past, fixed_history)
                require(reason is not None and proof['reason'] == reason)
                distinct_from([proof['no_switch_ref']], past | record_refs(proof['facts']))
                coord = proof['facts']['coordination']
                frozen = coord is not None and coord['result'] == 'frozen'
            elif stage in ('checked-not-switched', 'switch-pending-verification'):
                is_switch = stage == 'switch-pending-verification'
                require(admit(proof, req, at, last_at, prepared, prepared_at, past, fixed_history,
                              switched=is_switch) is None)
                if is_switch:
                    other = {k: v for k, v in proof.items() if k != 'switch_ref'}
                    distinct_from([proof['switch_ref']], past | record_refs(other))
                    switch_count, observed_at, admission_at, admission = 1, at, at, 'consistent'
            elif stage in ('outcome-unknown', 'rollback-unverified', 'post-verification-fault'):
                unknown = stage == 'outcome-unknown'
                exact(proof, {'incident_ref', 'admission'} if unknown else {'incident_ref'},
                      optional={'previous_build'} if unknown and state == 'request-only' else ())
                ref(proof['incident_ref'])
                distinct_from([proof['incident_ref']], past)
                if stage == 'post-verification-fault':
                    require(resolution == 'externally-verified')
                    late_fault = True
                if unknown:
                    incident = {proof['incident_ref']}
                    snapshot = proof['admission']
                    if switch_count == 1:
                        require(snapshot is None)  # Preserve the already-recorded switch snapshot.
                    else:
                        switch_count, admission, admission_reason = None, 'unverified', 'missing-evidence'
                        if snapshot is not None:
                            when = snapshot.get('at') if isinstance(snapshot, dict) else None
                            require(timestamp(when) and last_at <= when <= at)
                            tied = when in (last_at, at)
                            exact(snapshot, {'at', 'facts', 'order_ref'} if tied else {'at', 'facts'})
                            facts = snapshot['facts']
                            require(isinstance(facts, dict))
                            # A valid incident/snapshot record can report a failed line-order
                            # claim. Exclude only that new role from envelope collision checks.
                            other_refs = record_refs({k: v for k, v in facts.items() if k != 'line_order'})
                            distinct_from(incident, other_refs)
                            reserved = incident.copy()
                            if tied:
                                order_ref = snapshot['order_ref']
                                ref(order_ref)
                                distinct_from([order_ref], past | incident | other_refs)
                                reserved.add(order_ref)
                            admission_reason = admit(facts, req, when, last_at, prepared, prepared_at,
                                                     past | reserved, fixed_history)
                            admission_at = when
                            admission = ('consistent' if admission_reason is None else
                                         'unverified' if admission_reason == 'missing-evidence' else 'not-met')
                    if 'previous_build' in proof:
                        supplied = incident | (record_refs(snapshot) if snapshot is not None else set())
                        previous = sealed_previous(proof['previous_build'], req, at, past | supplied)
                frozen, reconciled, resolution = True, None, None
            elif stage == 'switch-anomaly':
                exact(proof, {'switch_count', 'switched_at', 'ledger_ref'})
                ref(proof['ledger_ref'])
                distinct_from([proof['ledger_ref']], past)
                n, when = switch_observation(proof, at)
                require(frozen and (n > 1 or (n == 1 and (admission != 'consistent' or when != admission_at))))
                require(switch_count is None or (n >= switch_count and (n != 1 or when == observed_at)))
                if n == 1 and admission == 'consistent':
                    admission, admission_reason = 'unverified', 'missing-evidence'
                switch_count, observed_at, anomaly = n, when, True
            else:
                n, when = verify_run(stage, proof, req, prepared, previous, at, past)
                require(switch_count is None or (n == switch_count and when == observed_at))
                if stage == 'externally-verified':
                    require(not late_fault and not anomaly and n == 1
                            and admission == 'consistent' and when == admission_at)
                if stage == 'rolled-back' and (n > 1 or admission != 'consistent' or when != admission_at):
                    if n == 1 and admission == 'consistent':
                        admission, admission_reason = 'unverified', 'missing-evidence'
                    frozen, anomaly = True, True
                switch_count, observed_at, resolution = n, when, stage
                if frozen:
                    reconciled = proof['evidence']['batch_ledger']
        past.update(record_refs(proof))
        state, last_at = stage, at
    return {'claimed_stage': state, 'reason': reason, 'recorded_switch_count': switch_count,
            'frozen_targets': list(TARGETS) if frozen else [], 'admission': admission,
            'admission_reason': admission_reason, 'switch_anomaly': anomaly, 'resolution': resolution}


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
