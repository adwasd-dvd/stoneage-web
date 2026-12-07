"""Compare committed server Go sources with the source tree of a built candidate."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess


def production(path):
    return path.endswith(".go") and not path.endswith("_test.go") and not path.startswith("tools/")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repository", type=Path)
    parser.add_argument("revision")
    parser.add_argument("candidate_server", type=Path)
    args = parser.parse_args()

    def git(*command):
        return subprocess.check_output(["git", "-C", args.repository, *command])

    revision = git("rev-parse", "--verify", "--end-of-options", args.revision + "^{commit}").decode().strip()
    records = git("ls-tree", "-rz", revision + ":server").split(b"\0")
    committed = {}
    for record in filter(None, records):
        metadata, name = record.split(b"\t", 1)
        path = name.decode()
        if production(path):
            committed[path] = metadata.split()[2].decode()

    if not (args.candidate_server / "go.mod").is_file():
        parser.error("candidate_server must be the server module containing go.mod")
    algorithm = git("rev-parse", "--show-object-format").decode().strip()
    candidate = {}
    for file in args.candidate_server.rglob("*.go"):
        path = file.relative_to(args.candidate_server).as_posix()
        if production(path):
            data = file.read_bytes()
            candidate[path] = hashlib.new(algorithm, f"blob {len(data)}\0".encode() + data).hexdigest()
    differences = []
    for path in sorted(committed.keys() | candidate.keys()):
        if committed.get(path) != candidate.get(path):
            differences.append(dict(path=path, committed=committed.get(path), candidate=candidate.get(path)))
    print(json.dumps(dict(revision=revision, differences=differences), ensure_ascii=False, indent=2))
    return int(bool(differences))


if __name__ == "__main__":
    raise SystemExit(main())
