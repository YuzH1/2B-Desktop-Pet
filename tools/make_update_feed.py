"""Create the small 2B-Update.json asset to upload with a GitHub release."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import struct

APP_ASSETS = {
    "2B-Desktop-Pet-x64.exe": 0x8664,
    "2B-Desktop-Pet-ARM64.exe": 0xAA64,
}
MAX_EXE = 40 << 20
TAG = re.compile(r"v(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})(\.(0|[1-9][0-9]{0,5}))?")
REPO = re.compile(r"[a-z0-9_.-]{1,100}/[a-z0-9_.-]{1,100}")


def file_entry(path: Path, machine: int) -> dict:
    size = path.stat().st_size
    if not (256 <= size <= MAX_EXE):
        raise ValueError(f"{path.name}: invalid executable size")
    with path.open("rb") as f:
        start = f.read(64)
        ptr = struct.unpack_from("<I", start, 60)[0]
        if start[:2] != b"MZ" or not (64 <= ptr <= size - 94):
            raise ValueError(f"{path.name}: not a Windows executable")
        f.seek(ptr)
        pe = f.read(94)
        if (
            pe[:4] != b"PE\x00\x00"
            or struct.unpack_from("<H", pe, 4)[0] != machine
            or struct.unpack_from("<H", pe, 24)[0] != 0x20B
            or struct.unpack_from("<H", pe, 92)[0] != 2
        ):
            raise ValueError(f"{path.name}: wrong Windows executable architecture or subsystem")
        f.seek(0)
        h = hashlib.sha256()
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return {"sha256": h.hexdigest(), "size": size}


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", default="yuzh1/2b-desktop-pet")
    ap.add_argument("--tag", required=True)
    ap.add_argument("--assets", required=True, type=Path)
    ap.add_argument("--out", type=Path, default=Path("2B-Update.json"))
    args = ap.parse_args()
    repo = args.repo.lower()
    if not REPO.fullmatch(repo) or any(part in (".", "..") for part in repo.split("/")):
        ap.error("invalid repository, expected owner/name")
    if not TAG.fullmatch(args.tag):
        ap.error("tag must be a stable vMAJOR.MINOR[.PATCH] tag")
    if args.out.name != "2B-Update.json":
        ap.error("the release asset must be named 2B-Update.json")
    feed = {
        "schema": 1,
        "repository": repo,
        "version": args.tag,
        "assets": {name: file_entry(args.assets / name, machine) for name, machine in APP_ASSETS.items()},
    }
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(feed, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
