"""A failed release must leave the previous local feed available."""

import json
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
    for name in ("disk.raw.zst", "installer.raw.zst"):
        (build / name).write_text(name)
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

        with check.assertRaises(subprocess.CalledProcessError):
            stage.stage(build, mirror, trust, old, *provenance)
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
        with (
            patch.object(Path, "replace", side_effect=InterruptedError),
            check.assertRaises(InterruptedError),
        ):
            stage.stage(build, mirror, trust, replacement, *provenance)
        verify(build, mirror, trust, *provenance)
        unchanged()

        # Unresolved rights permit a private rehearsal, never redistribution.
        assert "steam" in stage.stage(build, mirror, trust, replacement, *provenance)
        assert current.resolve(strict=True) == current.parent / "2"
        assert "steam" in verify(build, mirror, trust, *provenance)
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
