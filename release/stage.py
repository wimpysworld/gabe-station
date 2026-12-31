"""Build, sign and verify a private release. Nothing is uploaded."""

import argparse
import fcntl
import hashlib
import json
import os
import re
import shutil
import subprocess
from pathlib import Path
from tempfile import TemporaryDirectory

MEDIA = {"disk.raw.zst", "installer.raw.zst"}
SIGNED = {"SHA256SUMS", "SHA256SUMS.gpg"}


def pair(board, channel, version):
    if board not in ("vm", "bc250") or channel not in (
        "development",
        "testing",
        "stable",
    ):
        raise ValueError("Unknown board or channel")
    if not re.fullmatch(r"[0-9][A-Za-z0-9.-]{0,25}", version):
        raise ValueError("Invalid release version")
    return {
        f"gabe-station-{board}-{channel}_{version}.{part}" for part in ("efi", "store")
    }


def layout(identity):
    board, channel, version = (
        identity["board"],
        identity["channel"],
        identity["version"],
    )
    names = pair(board, channel, version)
    return (
        Path("r2") / board / channel / version,
        Path("github") / f"{board}-{channel}-{version}",
        names,
    )


def record(path):
    if not path.is_file() or not path.stat().st_size:
        raise ValueError(f"Missing or empty file: {path}")
    with path.open("rb") as stream:
        digest = hashlib.file_digest(stream, "sha256").hexdigest()
    return {"size": path.stat().st_size, "sha256": digest}


def records(directory, names):
    return {name: record(directory / name) for name in names}


def checksums(files):
    return "".join(
        f"{files[name]['sha256']}  {name}\n" for name in sorted(files)
    ).encode()


def sign(directory, names, signing_home):
    home = signing_home.resolve(strict=True)
    if home == (Path.home() / ".gnupg").resolve() or home.stat().st_mode & 0o077:
        raise ValueError("Use a dedicated private signing directory with mode 0700")
    sums = directory / "SHA256SUMS"
    files = records(directory, names)
    sums.write_bytes(checksums(files))
    gpg = ["gpg", "--no-options", "--homedir", home, "--batch"]
    subprocess.run(
        [*gpg, "--detach-sign", "--output", directory / "SHA256SUMS.gpg", sums],
        check=True,
    )
    return files


def write_feed(release, dest, board, channel, version, signing_home):
    names = pair(board, channel, version)
    if {path.name for path in release.iterdir()} != names:
        raise ValueError(f"Wrong update pair in {release}")
    dest.mkdir(parents=True, exist_ok=True)
    if any(dest.iterdir()):
        raise ValueError(f"Feed already exists: {dest}")
    for name in names:
        shutil.copyfile(release / name, dest / name)
    return sign(dest, names, signing_home)


def public_keys(trust):
    # Only pass GnuPG's public export to Nix. Reject secret, mixed or trailing data.
    data = trust.read_bytes()
    with TemporaryDirectory() as home:
        public = subprocess.check_output(
            [
                "gpg",
                "--no-options",
                "--quiet",
                "--homedir",
                home,
                "--batch",
                "--no-autostart",
                "--import-options",
                "import-export",
                "--import",
            ],
            input=data,
        )
    if not public or public != data:
        raise ValueError("Expected binary OpenPGP public key exports")
    return public


def metadata(build, objects, trust, revision, lock, identity):
    from audit import audit

    if json.loads((build / "identity.json").read_bytes()) != identity:
        raise ValueError("Build identity does not match the requested release")
    public = public_keys(trust)
    if public != (build / "public.gpg").read_bytes():
        raise ValueError("Build keyring does not match the trusted keys")
    r2, _, _ = layout(identity)
    files = {str(r2 / name): info for name, info in objects.items()}
    report = audit(build)
    if report["board"] != identity["board"]:
        raise ValueError("Audited closure does not match the requested board")
    blockers = report["blockers"]
    index = dict(identity, revision=revision, lock=lock, files=files, blockers=blockers)
    notes = build / "notes.json"
    if notes.exists() and (text := json.loads(notes.read_bytes()).get("releaseNotes")):
        index["releaseNotes"] = text
    return {
        "index.json": json.dumps(index, sort_keys=True, indent=2).encode() + b"\n",
        "audit.json": json.dumps(report, sort_keys=True, indent=2).encode() + b"\n",
        "public.gpg": public,
    }, index


def check_files(directory, names):
    if directory.is_symlink() or {p.name for p in directory.iterdir()} != names:
        raise ValueError(f"Unexpected release layout: {directory}")
    for path in directory.iterdir():
        if path.is_symlink() or (path.name != "metadata" and not path.is_file()):
            raise ValueError(f"Unexpected release entry: {path}")


def check_signature(directory, files, trust):
    sums = directory / "SHA256SUMS"
    if sums.read_bytes() != checksums(files):
        raise ValueError(f"Incorrect checksums: {sums}")
    subprocess.run(
        ["gpgv", "--keyring", trust.resolve(), directory / "SHA256SUMS.gpg", sums],
        check=True,
    )


def verify_feed(build, feed, trust, revision, lock, identity):
    _, _, names = layout(identity)
    check_files(feed, names | MEDIA | SIGNED | {"metadata"})
    objects = records(feed, names | MEDIA | SIGNED)
    expected, index = metadata(build, objects, trust, revision, lock, identity)
    assets = feed / "metadata"
    check_files(assets, expected.keys() | SIGNED)
    for name, data in expected.items():
        if (assets / name).read_bytes() != data:
            raise ValueError(f"Incorrect release metadata: {name}")
    check_signature(assets, records(assets, expected), trust)
    check_signature(feed, {name: objects[name] for name in names}, trust)
    for name in names | MEDIA:
        source = build / "release" / name if name in names else build / name
        if record(source) != objects[name]:
            raise ValueError(f"File does not match the build: {name}")
    return index


def check_assets(assets, source):
    check_files(assets, {path.name for path in source.iterdir()})
    for path in assets.iterdir():
        if path.stat().st_size >= 2**31:
            raise ValueError(f"GitHub asset must be smaller than 2 GiB: {path}")
        if record(path) != record(source / path.name):
            raise ValueError(f"Metadata copies differ: {path}")


def verify(build, mirror, trust, revision, lock, identity):
    r2, github, _ = layout(identity)
    index = verify_feed(build, mirror / r2, trust, revision, lock, identity)
    check_assets(mirror / github, mirror / r2 / "metadata")
    return index


def stage(build, mirror, trust, signing_home, revision, lock, identity):
    r2, github, _ = layout(identity)
    if signing_home.resolve().is_relative_to(mirror.resolve()):
        raise ValueError("Keep signing keys outside the mirror")
    current = mirror / r2.parent / "current"
    current.parent.mkdir(parents=True, exist_ok=True)
    (mirror / github).parent.mkdir(parents=True, exist_ok=True)
    with (
        (mirror / ".stage.lock").open("a") as guard,
        TemporaryDirectory(dir=mirror) as temporary,
    ):
        fcntl.flock(guard, fcntl.LOCK_EX)
        if current.is_symlink():
            previous = current.readlink().name
            ordered = subprocess.run(
                ["sort", "--version-sort", "--check=quiet", "--unique"],
                input=f"{previous}\n{r2.name}\n",
                text=True,
                check=False,
            )
            if ordered.returncode:
                raise FileExistsError(f"Release {r2.name} is not newer than {previous}")
        elif current.exists():
            raise FileExistsError(f"Not a mirror pointer: {current}")
        candidate = Path(temporary)
        pointer = candidate / "current"
        pointer.symlink_to(r2.name)
        feed = candidate / r2
        assets = candidate / github
        if os.path.lexists(mirror / r2):
            # The feed moved first. Reuse its signatures, never sign a retry.
            if not os.path.lexists(mirror / github):
                verify_feed(build, mirror / r2, trust, revision, lock, identity)
                source = mirror / r2 / "metadata"
                shutil.copytree(source, assets)
                check_assets(assets, source)
                assets.rename(mirror / github)
        else:
            if os.path.lexists(mirror / github):
                raise FileExistsError(f"Release already exists: {mirror / github}")
            objects = write_feed(
                build / "release",
                feed,
                identity["board"],
                identity["channel"],
                identity["version"],
                signing_home,
            )
            for name in MEDIA:
                shutil.copyfile(build / name, feed / name)
            objects.update(records(feed, MEDIA | SIGNED))
            data, _ = metadata(build, objects, trust, revision, lock, identity)
            assets.mkdir(parents=True)
            for name, content in data.items():
                (assets / name).write_bytes(content)
            sign(assets, data, signing_home)
            shutil.copytree(assets, feed / "metadata")
            verify(build, candidate, trust, revision, lock, identity)
            feed.rename(mirror / r2)
            assets.rename(mirror / github)
        index = verify(build, mirror, trust, revision, lock, identity)
        pointer.replace(current)
        return index


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("stage", "verify"))
    for field in ("board", "channel", "version", "url"):
        parser.add_argument("--" + field, required=True)
    parser.add_argument("--trust", type=Path, required=True)
    parser.add_argument("--signing-home", type=Path)
    parser.add_argument("--mirror", type=Path, required=True)
    args = parser.parse_args()
    if (args.action == "stage") != bool(args.signing_home):
        parser.error("Supply --signing-home only for stage")
    if args.trust.resolve().is_relative_to(args.mirror.resolve()):
        parser.error("Supply trusted public keys independently of the mirror")
    if subprocess.check_output(["git", "status", "--porcelain"]):
        parser.error("Build from a clean checkout")
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    lock = json.loads(
        subprocess.check_output(["git", "show", revision + ":flake.lock"])
    )
    identity = {
        "board": args.board,
        "channel": args.channel,
        "version": args.version,
        "url": args.url,
    }
    with TemporaryDirectory() as temp:
        trust = Path(temp) / "public.gpg"
        trust.write_bytes(public_keys(args.trust))
        build = Path(temp) / "build"
        expression = """
          let flake = builtins.getFlake (
            "git+file://" + toString ./. + "?rev=" + builtins.getEnv "REVISION"
          );
          in
          flake.lib.buildRelease ((builtins.fromJSON (builtins.getEnv "IDENTITY")) // {
            keyring = /. + builtins.getEnv "PUBLIC_KEY";
          })
        """
        subprocess.run(
            ["nix", "build", "--out-link", build, "--impure", "--expr", expression],
            env=dict(
                os.environ,
                REVISION=revision,
                IDENTITY=json.dumps(identity),
                PUBLIC_KEY=str(trust),
            ),
            check=True,
        )
        if args.action == "stage":
            index = stage(
                build, args.mirror, trust, args.signing_home, revision, lock, identity
            )
        else:
            index = verify(build, args.mirror, trust, revision, lock, identity)
        _, github, _ = layout(identity)
        print(f"Verified private release: {args.board}-{args.channel}-{args.version}")
        print(f"Revision: {index['revision']}")
        print(f"Signed index: {args.mirror / github / 'index.json'}")
        print("SHA-256:")
        for path, info in sorted(index["files"].items()):
            print(f"{info['sha256']}  {args.mirror / path}")
        for reason in index["blockers"]:
            print(f"Redistribution blocked: {reason}")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(str(error))
