"""Package existing target binaries. macOS app and DMG packaging runs on macOS."""

import argparse
import hashlib
import os
import plistlib
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
VERSION = (ROOT / "internal/release/VERSION").read_text().strip()


def run(*args, **kwargs):
    return subprocess.run(args, cwd=ROOT, check=True, **kwargs)


def copy_executable(source, destination):
    destination.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(source, destination)
    destination.chmod(0o755)


def add_docs(destination, target, arch, go):
    shutil.copyfile(ROOT / "docs/INSTALL.md", destination / "README.md")
    (destination / "VERSION").write_text(VERSION + "\n", encoding="utf-8")
    deps = run(
        go, "list", "-deps", "-f", "{{with .Module}}{{.Path}}\t{{.Dir}}{{end}}",
        "./cmd/keybox", "./cmd/keybox-gui",
        env={**os.environ, "GOOS": target, "GOARCH": arch, "CGO_ENABLED": "1"},
        capture_output=True, text=True,
    )
    modules = {line for line in deps.stdout.splitlines() if "\t" in line}
    goroot = Path(run(go, "env", "GOROOT", capture_output=True, text=True).stdout.strip())
    go_license = goroot / "LICENSE"
    if not go_license.is_file():
        # Debian and Ubuntu place copyright notices alongside package docs.
        go_license = goroot.parent.parent / "share/doc" / (goroot.name.replace("go-", "golang-", 1) + "-go") / "copyright"
    notices = [("Go", go_license)]
    for line in sorted(modules):
        name, directory = line.split("\t", 1)
        if name == "keybox" or not directory:
            continue
        module = Path(directory)
        for base in (module, module / "glfw"):
            for item in sorted(base.glob("*")):
                if item.is_file() and item.name.lower().startswith(("license", "copying", "notice")):
                    notices.append((name, item))
    with (destination / "THIRD_PARTY_NOTICES.txt").open("w", encoding="utf-8") as out:
        for name, license_file in notices:
            out.write(f"\n{name} — {license_file.name}\n\n")
            out.write(license_file.read_text(encoding="utf-8", errors="replace"))
            out.write("\n")


def package_linux(source, stage, output, name, ver, arch):
    with tarfile.open(output / (name + ".tar.gz"), "w:gz") as out:
        out.add(stage, arcname=name)
    debian = stage.parent / "deb"
    control = debian / "DEBIAN"
    control.mkdir(parents=True)
    (control / "control").write_text(
        "Package: keybox\n"
        f"Version: {ver}\n"
        "Section: utils\nPriority: optional\n"
        f"Architecture: {arch}\n"
        "Maintainer: KeyBox contributors\n"
        "Depends: libc6, libgl1, libegl1, libwayland-client0, libx11-6, libxcursor1, libxext6, libxi6, libxinerama1, libxrandr2, libxxf86vm1\n"
        "Recommends: xdg-desktop-portal, xdg-desktop-portal-gtk, fonts-noto-cjk\n"
        "Description: Local age encryption and encrypted key management\n",
        encoding="utf-8",
    )
    for tool in ("keybox", "keybox-gui"):
        copy_executable(source / tool, debian / "usr/bin" / tool)
    apps = debian / "usr/share/applications"
    apps.mkdir(parents=True)
    (apps / "local.keybox.desktop").write_text(
        "[Desktop Entry]\nType=Application\nName=KeyBox\n"
        "Exec=keybox-gui\nTerminal=false\nCategories=System;Security;\n",
        encoding="utf-8",
    )
    docs = debian / "usr/share/doc/keybox"
    docs.mkdir(parents=True)
    for filename in ("README.md", "VERSION", "THIRD_PARTY_NOTICES.txt"):
        shutil.copyfile(stage / filename, docs / filename)
    run("dpkg-deb", "--root-owner-group", "--build", debian, output / f"keybox_{ver}_{arch}.deb")


def package_windows(stage, output, name):
    shutil.copyfile(stage / "KeyBox.exe", output / (name + ".exe"))
    with zipfile.ZipFile(output / (name + ".zip"), "w", compression=zipfile.ZIP_DEFLATED) as out:
        for item in sorted(stage.rglob("*")):
            if item.is_file():
                out.write(item, item.relative_to(stage.parent))


def package_macos(source, stage, output, name):
    if sys.platform != "darwin":
        raise SystemExit("macOS app signing and DMG packaging require a native macOS build")
    bundle = stage / "KeyBox.app"
    contents = bundle / "Contents"
    copy_executable(source / "keybox-gui", contents / "MacOS/KeyBox")
    for doc in ("README.md", "THIRD_PARTY_NOTICES.txt"):
        resources = contents / "Resources"
        resources.mkdir(exist_ok=True)
        shutil.copyfile(stage / doc, resources / doc)
    with (contents / "Info.plist").open("wb") as out:
        plistlib.dump({
            "CFBundleDevelopmentRegion": "en", "CFBundleExecutable": "KeyBox",
            "CFBundleIdentifier": "local.keybox.desktop", "CFBundleInfoDictionaryVersion": "6.0",
            "CFBundleName": "KeyBox", "CFBundlePackageType": "APPL",
            "CFBundleShortVersionString": VERSION.split("-", 1)[0],
            "CFBundleVersion": VERSION.split("-", 1)[0], "NSHighResolutionCapable": True,
        }, out)
    run("codesign", "--force", "--sign", "-", "--timestamp=none", bundle)
    run("codesign", "--verify", "--strict", bundle)
    run("ditto", "-c", "-k", "--keepParent", bundle, output / (name + "-app.zip"))
    (stage / "Applications").symlink_to("/Applications")
    run("hdiutil", "create", "-volname", "KeyBox", "-srcfolder", stage,
        "-format", "UDZO", output / (name + ".dmg"))


def checksums(directory):
    lines = []
    for item in sorted(directory.iterdir()):
        if item.is_file() and item.name != "SHA256SUMS":
            with item.open("rb") as src:
                digest = hashlib.file_digest(src, "sha256").hexdigest()
            lines.append(f"{digest}  {item.name}\n")
    temporary = directory / "SHA256SUMS.tmp"
    temporary.write_text("".join(lines), encoding="utf-8")
    temporary.replace(directory / "SHA256SUMS")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--os", required=True, choices=("linux", "windows", "darwin"))
    parser.add_argument("--arch", required=True, choices=("amd64", "arm64"))
    parser.add_argument("--bin", required=True, type=Path)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--go", default="go")
    args = parser.parse_args()
    if not re.fullmatch(r"\d+\.\d+\.\d+(?:-[a-z0-9.]+)?", VERSION):
        raise SystemExit("invalid version")
    source, output = args.bin.resolve(), args.out.resolve()
    output.mkdir(parents=True, exist_ok=True)
    if any(output.iterdir()):
        raise SystemExit("use an empty output directory")
    name = f"KeyBox-{VERSION}-{args.os}-{args.arch}"
    with tempfile.TemporaryDirectory(prefix="keybox-package-") as temporary:
        stage = Path(temporary) / name
        stage.mkdir()
        add_docs(stage, args.os, args.arch, args.go)
        if args.os == "linux":
            for tool in ("keybox", "keybox-gui"):
                copy_executable(source / tool, stage / tool)
            package_linux(source, stage, output, name, VERSION.replace("-", "~", 1), args.arch)
        elif args.os == "windows":
            copy_executable(source / "keybox-gui.exe", stage / "KeyBox.exe")
            copy_executable(source / "keybox.exe", stage / "cli/keybox.exe")
            package_windows(stage, output, name)
        else:
            copy_executable(source / "keybox", stage / "cli/keybox")
            package_macos(source, stage, output, name)
    checksums(output)


if __name__ == "__main__":
    main()
