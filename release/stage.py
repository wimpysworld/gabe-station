"""Build, sign, verify and transfer a private release. Nothing is uploaded."""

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
PART_SIZE = 5_363_466_240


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


def verify_transfer(feed, assets, trust, identity):
    r2, _, names = layout(identity)
    metadata = feed / "metadata"
    documents = {"index.json", "audit.json", "public.gpg"}
    check_files(metadata, documents | SIGNED)
    files = records(metadata, documents)
    check_signature(metadata, files, trust)
    if (metadata / "public.gpg").read_bytes() != trust.read_bytes():
        raise ValueError("Release keyring does not match the trusted keys")
    index = json.loads((metadata / "index.json").read_bytes())
    if any(index.get(key) != value for key, value in identity.items()):
        raise ValueError("Signed identity does not match the requested release")
    check_files(feed, names | MEDIA | SIGNED | {"metadata"})
    for name in names | MEDIA | SIGNED:
        if (feed / name).stat().st_size > 5_492_189_429_760:
            raise ValueError(f"Object exceeds the R2 size limit: {feed / name}")
    objects = records(feed, names | MEDIA | SIGNED)
    if index.get("files") != {str(r2 / key): info for key, info in objects.items()}:
        raise ValueError(f"Objects do not match the signed index: {feed}")
    check_signature(feed, {name: objects[name] for name in names}, trust)
    check_assets(assets, metadata)
    return index, files | records(metadata, SIGNED)


def copy_object(source, dest):
    size = Path(source).stat().st_size
    if size <= PART_SIZE:
        return shutil.copyfile(source, dest)
    with TemporaryDirectory(dir=Path(dest).parent) as parts:
        prefix = Path(parts) / "part"
        subprocess.run(
            ["split", "-b", str(PART_SIZE), "-d", "-a", "4", source, prefix],
            check=True,
        )
        with open(dest, "xb") as output:
            for number in range((size + PART_SIZE - 1) // PART_SIZE):
                with open(f"{prefix}{number:04d}", "rb") as part:
                    shutil.copyfileobj(part, output)
    return dest


def transfer(mirror, target, trust, identity):
    r2, github, _ = layout(identity)
    lock = target / ".stage.lock"
    for path in (lock, target / r2, target / github):
        if any(p.is_symlink() for p in (path, *path.parents)):
            raise ValueError(f"Symlink in transfer path: {path}")
    target.mkdir(parents=True, exist_ok=True)
    with lock.open("a") as guard, TemporaryDirectory(dir=target) as temporary:
        fcntl.flock(guard, fcntl.LOCK_EX)
        source = verify_transfer(mirror / r2, mirror / github, trust, identity)
        candidate = Path(temporary)
        pending = {}
        for name in (r2, github):
            if not (target / name).exists():
                pending[name] = candidate / name
                shutil.copytree(mirror / name, pending[name], copy_function=copy_object)
        if pending:
            feed = pending.get(r2, target / r2)
            assets = pending.get(github, target / github)
            if verify_transfer(feed, assets, trust, identity) != source:
                raise ValueError("Candidate differs from the signed source")
            for name, path in pending.items():
                (target / name).parent.mkdir(parents=True, exist_ok=True)
                path.rename(target / name)
        if verify_transfer(target / r2, target / github, trust, identity) != source:
            raise ValueError("Target differs from the signed source")
        return source[0]


def report(index, root, identity):
    _, github, _ = layout(identity)
    print(f"Verified private release: {github.name}")
    print(f"Revision: {index['revision']}")
    print(f"Signed index: {root / github / 'index.json'}")
    print("SHA-256:")
    for path, info in sorted(index["files"].items()):
        print(f"{info['sha256']}  {root / path}")
    for reason in index["blockers"]:
        print(f"Redistribution blocked: {reason}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("stage", "verify", "transfer"))
    for field in ("board", "channel", "version", "url"):
        parser.add_argument("--" + field, required=True)
    parser.add_argument("--trust", type=Path, required=True)
    parser.add_argument("--signing-home", type=Path)
    parser.add_argument("--mirror", type=Path, required=True)
    parser.add_argument("--target", type=Path)
    args = parser.parse_args()
    if (args.action == "stage") != bool(args.signing_home):
        parser.error("Supply --signing-home only for stage")
    if (args.action == "transfer") != bool(args.target):
        parser.error("Supply --target only for transfer")
    if args.trust.resolve().is_relative_to(args.mirror.resolve()):
        parser.error("Supply trusted public keys independently of the mirror")
    identity = {
        "board": args.board,
        "channel": args.channel,
        "version": args.version,
        "url": args.url,
    }
    if args.target:
        mirror, target = args.mirror.resolve(), args.target.resolve()
        if mirror.is_relative_to(target) or target.is_relative_to(mirror):
            parser.error("Use separate mirror and target directories")
        if args.trust.resolve().is_relative_to(target):
            parser.error("Supply trusted public keys independently of the target")
    with TemporaryDirectory() as temp:
        trust = Path(temp) / "public.gpg"
        trust.write_bytes(public_keys(args.trust))
        if args.target:
            index = transfer(args.mirror, args.target, trust, identity)
            return report(index, args.target, identity)
        if subprocess.check_output(["git", "status", "--porcelain"]):
            parser.error("Build from a clean checkout")
        revision = subprocess.check_output(
            ["git", "rev-parse", "HEAD"], text=True
        ).strip()
        lock = json.loads(
            subprocess.check_output(["git", "show", revision + ":flake.lock"])
        )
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
        report(index, args.mirror, identity)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(str(error))
