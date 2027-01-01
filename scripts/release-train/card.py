"""Read a PM stage report offline. Does not grant a release."""
import json
import sys

from train import release_card
from versions import ledger

if __name__ == "__main__":
    report = json.load(sys.stdin)
    m = report["manifest"]
    print(json.dumps(release_card(ledger(m["sha"], m["old"]), m, report["seal"]), indent=2))
