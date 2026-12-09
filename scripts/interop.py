"""Generate or verify disposable shared fixtures using an actual KeyBox CLI."""

import argparse
import hashlib
import subprocess
from pathlib import Path


def cli(binary, *args, capture=False):
    return subprocess.run([str(binary.resolve()), *map(str, args)], check=True,
                          capture_output=capture).stdout


def hash_file(path):
    with path.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("produce", "consume", "verify"))
    parser.add_argument("binary", type=Path)
    parser.add_argument("fixture", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    fixture, output = args.fixture, args.output
    if args.mode == "produce":
        fixture.mkdir(parents=True, exist_ok=False)
        payload = output / "payload.bin"
        output.mkdir(parents=True, exist_ok=True)
        block = bytes(range(256)) * 4096
        with payload.open("wb") as file:
            for _ in range(8):
                file.write(block)
        print("Creating a disposable public/private test pair.")
        cli(args.binary, "keygen", "-o", fixture / "fixture.key", capture=True)
        cli(args.binary, "keyexport", "-i", fixture / "fixture.key", "-o", fixture / "fixture.pub")
        (fixture / "payload.sha256").write_text(hash_file(payload) + "\n", encoding="ascii")
        cli(args.binary, "encrypt", "-R", fixture / "fixture.pub", "-o", fixture / "shared.age", payload)
        cli(args.binary, "encrypt", "--armor", "-R", fixture / "fixture.pub", "-o", fixture / "shared.asc", payload)
        return
    output.mkdir(parents=True, exist_ok=True)
    expected = (fixture / "payload.sha256").read_text().strip()
    if args.mode == "consume":
        for filename in ("shared.age", "shared.asc"):
            result = output / (filename + ".bin")
            cli(args.binary, "decrypt", "-i", fixture / "fixture.key", "-o", result, fixture / filename)
            if hash_file(result) != expected:
                raise SystemExit("foreign ciphertext recovered different bytes")
        cli(args.binary, "encrypt", "-R", fixture / "fixture.pub",
            "-o", output / "roundtrip.age", output / "shared.age.bin")
        print("Shared 8 MiB binary and Armor fixtures decrypted and matched; reciprocal ciphertext generated.")
        return
    for ciphertext in sorted(output.rglob("roundtrip.age")):
        result = ciphertext.with_suffix(".verified")
        cli(args.binary, "decrypt", "-i", fixture / "fixture.key", "-o", result, ciphertext)
        if hash_file(result) != expected:
            raise SystemExit(f"reciprocal ciphertext did not match: {ciphertext.parent.name}")
        print(f"Verified reciprocal ciphertext from {ciphertext.parent.name}.")
    if not list(output.rglob("roundtrip.age")):
        raise SystemExit("reciprocal ciphertext artifacts are missing")


if __name__ == "__main__":
    main()
