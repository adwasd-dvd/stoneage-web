"""Same assertions for both versions; the fixture builder supplies each native shape."""
import json
import subprocess
import sys
import unittest
from pathlib import Path

from test_preflight import switched


class LineBoundaryTest(unittest.TestCase):
    def test_each_line_inclusive_ten_seconds(self):
        for target in ('7640', '5150'):
            for ages in ((-1, -1), (0, 0), (10, 10), (11, 11), (30, 30), (31, 31), (0, 11)):
                with self.subTest(target=target, ages=ages):
                    doc = switched(target)
                    receipt = doc['receipts'][-1]
                    # Align only the receipt with its fixture window/status; ages stay identical.
                    receipt['at'] = 1000 if 'window' in doc['receipts'][0]['proof'] else 2_000_000_000
                    for line, age in zip(('L1', 'L2'), ages):
                        receipt['proof']['lines'][line]['at'] = receipt['at'] - age
                    result = subprocess.run([sys.executable, '-B', str(Path(__file__).with_name('preflight.py'))],
                                            input=json.dumps(doc), text=True, capture_output=True, timeout=5)
                    verdict = json.loads(result.stdout)
                    good = all(0 <= age <= 10 for age in ages)
                    self.assertIs(verdict['release_authorized'], False)
                    self.assertEqual((result.returncode, verdict['contract']),
                                     (0, 'consistent') if good else (2, 'invalid'))
