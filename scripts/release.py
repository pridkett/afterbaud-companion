#!/usr/bin/env python3
"""Package the current commit without contacting a module or toolchain server."""

import argparse
import gzip
import hashlib
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile


ROOT = Path(__file__).resolve().parents[1]
TARGETS = ("darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64")


def package(binary, archive):
    # Omit the host's timestamps, ownership, gzip filename and extended attributes.
    member = tarfile.TarInfo("companion")
    member.mode = 0o755
    member.size = binary.stat().st_size
    with archive.open("xb") as out, binary.open("rb") as src:
        with gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0) as gz:
            with tarfile.open(fileobj=gz, mode="w|", format=tarfile.USTAR_FORMAT) as tar:
                tar.addfile(member, src)
    return hashlib.sha256(archive.read_bytes()).hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version", help="release label, e.g. v0.1.0 or v0.1.0-rc1")
    parser.add_argument("output", type=Path, help="new directory outside the checkout")
    args = parser.parse_args()
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9][A-Za-z0-9.-]*)?", args.version):
        parser.error("expected vMAJOR.MINOR.PATCH with an optional prerelease suffix")
    output = args.output.resolve()
    if output.exists() or output == ROOT or ROOT in output.parents:
        parser.error("use a new output directory outside the checkout")

    rev = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    print("Packaging commit", rev, flush=True)
    env = dict(os.environ, GOENV="off", GOFLAGS="", GOWORK="off", GOPROXY="off", GONOPROXY="none",
               GOTOOLCHAIN="local", CGO_ENABLED="0", GOAMD64="v1", GOARM64="v8.0")
    flags = f"-s -w -X main.version={args.version} -X main.revision={rev}"
    with tempfile.TemporaryDirectory() as tmp:
        src = Path(tmp) / "src"
        dist = Path(tmp) / "dist"
        src.mkdir()
        dist.mkdir()
        snapshot = Path(tmp) / "source.tar"
        subprocess.run(["git", "archive", "-o", snapshot, rev, "go.mod", "go.sum",
                        "cmd", "internal"], cwd=ROOT, check=True)
        subprocess.run(["tar", "-xf", snapshot], cwd=src, check=True)

        checksums = []
        binary = Path(tmp) / "companion"
        for target in TARGETS:
            env["GOOS"], env["GOARCH"] = target.split("-")
            subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
                            "-ldflags", flags, "-o", binary, "./cmd/companion"],
                           cwd=src, env=env, check=True)
            archive = dist / f"companion-{args.version}-{target}.tar.gz"
            digest = package(binary, archive)
            checksums.append(f"{digest}  {archive.name}\n")
        (dist / "SHA256SUMS").write_text("".join(checksums), encoding="ascii")
        shutil.copytree(dist, output)
        print("".join(checksums), end="")


if __name__ == "__main__":
    main()
