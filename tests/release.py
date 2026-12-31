"""A failed release must leave the previous local feed available."""

import json
import shutil
import subprocess
import sys
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch

import audit
import stage
from stage import verify

keys = Path(sys.argv[1])
old = keys / "good"
replacement = keys / "wrong"
check = TestCase()

with TemporaryDirectory() as directory:
    root = Path(directory)
    build = root / "build"
    mirror = root / "mirror"
    current = mirror / "r2/vm/stable/current"
    previous = current.parent / "1"
    previous.mkdir(parents=True)
    (previous / "SHA256SUMS").write_bytes(b"previous")
    current.symlink_to("1")

    for name in ("system", "installer", "release"):
        (build / name).mkdir(parents=True)
    (build / "disk.raw.zst").write_text("disk")
    (build / "installer.raw.zst").write_bytes(b"installer" * 1024)
    for part in ("store", "efi"):
        (build / f"release/gabe-station-vm-stable_2.{part}").write_text(part)
    trust = root / "trusted.gpg"
    trust.write_bytes(
        subprocess.check_output(["gpg", "--homedir", replacement, "--export"])
    )
    (build / "public.gpg").write_bytes(trust.read_bytes())
    identity = {
        "board": "vm",
        "channel": "stable",
        "version": "2",
        "url": "http://10.0.2.2:8000",
    }
    (build / "identity.json").write_text(json.dumps(identity))
    provenance = ("a" * 40, {"nodes": {}}, identity)

    def unchanged():
        assert current.resolve(strict=True) == previous
        assert (current / "SHA256SUMS").read_bytes() == b"previous"

    policy = audit.licences()
    del policy["records"]["steam"]
    (root / "licences.json").write_text(json.dumps(policy))
    inventory = {
        "board": "vm",
        "reviewed": policy["reviewed"]["vm"],
        "outputs": {key: [] for key in audit.COMPONENTS},
    }
    inventory["outputs"]["steam"] = ["test-steam"]
    with patch.object(audit, "inventory", return_value=inventory):
        with (
            patch.object(audit, "__file__", str(root / "audit.py")),
            check.assertRaises(ValueError),
        ):
            stage.stage(build, mirror, trust, replacement, *provenance)
        unchanged()

        # Use the fixture build, but sign and verify with the real tools.
        run = subprocess.run

        def fixture(command, **kwargs):
            if command[0] == "git":
                result = {
                    "status": b"",
                    "rev-parse": provenance[0],
                    "show": json.dumps(provenance[1]),
                }
                return subprocess.CompletedProcess(command, 0, result[command[1]])
            if command[0] == "nix":
                command[command.index("--out-link") + 1].symlink_to(build)
                return subprocess.CompletedProcess(command, 0)
            return run(command, **kwargs)

        args = ["stage.py", "stage"]
        for name, value in identity.items():
            args.extend(["--" + name, value])
        args.extend(["--trust", str(trust), "--mirror", str(mirror)])
        with (
            patch.object(sys, "argv", [*args, "--signing-home", str(old)]),
            patch.object(subprocess, "run", fixture),
            redirect_stdout(StringIO()) as output,
            check.assertRaises(subprocess.CalledProcessError) as failure,
        ):
            stage.main()
        assert failure.exception.cmd[0] == "gpgv"
        assert not output.getvalue()
        unchanged()

        def reject(change):
            # Inject a fault after signing and run the real verifier before promotion.
            def damage(build, candidate, *args):
                change(candidate)
                return verify(build, candidate, *args)

            with patch.object(stage, "verify", damage), check.assertRaises(ValueError):
                stage.stage(build, mirror, trust, replacement, *provenance)
            unchanged()

        feed = Path("r2/vm/stable/2")
        reject(lambda root: (root / feed / "SHA256SUMS.gpg").unlink())
        notes = {"releaseNotes": "Fixes a crash when leaving a game."}
        (build / "notes.json").write_text(json.dumps(notes))

        def alter_notes(root):
            path = root / feed / "metadata/index.json"
            index = json.loads(path.read_bytes())
            assert index["releaseNotes"] == notes["releaseNotes"]
            index["releaseNotes"] = "Other notes"
            path.write_text(json.dumps(index, sort_keys=True, indent=2) + "\n")

        reject(alter_notes)
        reject(lambda root: (root / feed / "installer.raw.zst").unlink())
        reject(
            lambda root: (root / feed / "gabe-station-vm-stable_2.store").write_bytes(
                b"wrong"
            )
        )
        reject(lambda root: (root / "github/vm-stable-2/index.json").write_bytes(b"{}"))
        # The candidate is intact and correctly signed, but from a different build.
        reject(lambda _: (build / "disk.raw.zst").write_bytes(b"other"))

        # Interrupt both publication steps, then retry the same signed release.
        rename = Path.rename

        def interrupt(path, target):
            rename(path, target)
            raise InterruptedError

        with (
            patch.object(Path, "rename", interrupt),
            check.assertRaises(InterruptedError),
        ):
            stage.stage(build, mirror, trust, replacement, *provenance)
        unchanged()
        with check.assertRaises(ValueError):
            stage.stage(build, mirror, trust, replacement, "b" * 40, *provenance[1:])
        unchanged()

        github_index = mirror / "github/vm-stable-2/index.json"

        def damage_after_rename(path, target):
            rename(path, target)
            github_index.write_bytes(b"{}")

        with (
            patch.object(Path, "rename", damage_after_rename),
            check.assertRaises(ValueError),
        ):
            stage.stage(build, mirror, trust, replacement, *provenance)
        unchanged()
        github_index.write_bytes((mirror / feed / "metadata/index.json").read_bytes())

        with (
            patch.object(Path, "replace", side_effect=InterruptedError),
            check.assertRaises(InterruptedError),
        ):
            stage.stage(build, mirror, trust, replacement, *provenance)
        verify(build, mirror, trust, *provenance)
        unchanged()

        # Unresolved rights permit a private rehearsal, never redistribution.
        index = stage.stage(build, mirror, trust, replacement, *provenance)
        assert "steam" in index["blockers"]
        assert current.resolve(strict=True) == current.parent / "2"
        assert verify(build, mirror, trust, *provenance) == index
        (current.parent / "3").mkdir()
        current.unlink()
        current.symlink_to("3")
        with check.assertRaises(FileExistsError):
            stage.stage(build, mirror, trust, replacement, *provenance)
        assert current.readlink() == Path("3")

        with (
            patch.object(sys, "argv", ["audit.py", str(build)]),
            redirect_stdout(StringIO()) as output,
            check.assertRaises(SystemExit) as status,
        ):
            audit.main()
        assert status.exception.code == 1
        assert "steam" in json.loads(output.getvalue())["blockers"]

    target = root / "target"
    offer = target / feed.parent / "current"
    offer.parent.mkdir(parents=True)
    offer.write_bytes(b"1\n")
    args[1] = "transfer"
    args.extend(["--target", str(target)])

    def remove_part(command, **kwargs):
        result = run(command, **kwargs)
        if command[0] == "split":
            first, _ = sorted(Path(command[-1]).parent.iterdir())
            first.unlink()
        return result

    copyfile = shutil.copyfile

    def corrupt(source, dest):
        copyfile(source, dest)
        if Path(dest).name == "disk.raw.zst":
            with open(dest, "r+b") as disk:
                disk.write(b"!")

    with patch.object(sys, "argv", args), patch.object(stage, "PART_SIZE", 8192):
        with patch.object(subprocess, "run", remove_part), check.assertRaises(OSError):
            stage.main()
        assert not (target / feed).exists()
        assert offer.read_bytes() == b"1\n"
        with patch.object(shutil, "copyfile", corrupt), check.assertRaises(ValueError):
            stage.main()
        assert not (target / feed).exists()
        assert offer.read_bytes() == b"1\n"

        # Losing the second rename must not replace the verified R2 objects on retry.
        with (
            patch.object(Path, "rename", interrupt),
            check.assertRaises(InterruptedError),
        ):
            stage.main()
        assert not (target / "github/vm-stable-2").exists()
        assert offer.read_bytes() == b"1\n"
        installed = (target / feed).stat()
        stage.main()
        assert (target / feed).stat().st_ino == installed.st_ino
        with patch.object(audit, "inventory", return_value=inventory):
            assert verify(build, target, trust, *provenance) == index
        assert offer.read_bytes() == b"1\n"

        disk = target / feed / "disk.raw.zst"
        disk.write_bytes(b"wrong")
        with check.assertRaises(ValueError):
            stage.main()
        assert disk.read_bytes() == b"wrong"
        assert offer.read_bytes() == b"1\n"

        other = root / "old.gpg"
        other.write_bytes(
            subprocess.check_output(["gpg", "--homedir", old, "--export"])
        )
        args[args.index("--trust") + 1] = str(other)
        with check.assertRaises(subprocess.CalledProcessError) as failure:
            stage.main()
        assert failure.exception.cmd[0] == "gpgv"
        args[args.index("--trust") + 1] = str(trust)
        args[args.index("--channel") + 1] = "testing"
        shutil.copytree(mirror / feed, mirror / "r2/vm/testing/2")
        shutil.copytree(mirror / "github/vm-stable-2", mirror / "github/vm-testing-2")
        offer = target / "r2/vm/testing/current"
        offer.parent.mkdir(parents=True)
        offer.write_bytes(b"1\n")
        with check.assertRaisesRegex(ValueError, "identity"):
            stage.main()
        assert offer.read_bytes() == b"1\n"
