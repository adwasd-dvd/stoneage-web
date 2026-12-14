"""Build a new server library from the existing v2 catalog and the night or daytime route.

python3 scripts/append-dream-night.py [--day] current.json candidate.json
Use candidate.json as the server script library, never the single-route fixture.
"""
import argparse
import json
from pathlib import Path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("current", type=Path)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("--day", action="store_true", help="append the daytime route instead")
    args = parser.parse_args()
    library = json.loads(args.current.read_text(encoding="utf-8"))
    if library.get("version") != 2 or not library.get("programs"):
        parser.error("expected a populated v2 library")
    root = Path(__file__).resolve().parents[1]
    variant = "day" if args.day else "night"
    source = root / f"server/internal/activities/imports/dream-{variant}.json"
    route, = json.loads(source.read_text(encoding="utf-8"))["programs"]
    for entry in library["programs"]:
        if route["id"] in (entry["id"], *(entry.get("aliases") or [])):
            parser.error(f"{variant} route id already exists")
    library["programs"].append(route)
    with args.candidate.open("x", encoding="utf-8") as output:
        json.dump(library, output, ensure_ascii=False)


if __name__ == "__main__":
    main()
