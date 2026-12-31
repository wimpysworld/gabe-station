"""Inventory a private build. A successful inventory is not permission to publish."""

import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path

# Select the outputs covered by specific findings. The rest stay under runtime.
COMPONENTS = {
    "steam": r"steam-(jupiter-unwrapped|[0-9]|run|wrapped)",
    "bootstrap": r"steam-jupiter-unwrapped-",
    "substitutes": r"(steam|steam-unwrapped|steamwebhelper|gamescope)$",
    "proton": r"(proton|wine|dxvk|vkd3d)",
    "deck": r"(steamdeck-firmware|jupiter-dock-updater-bin)",
    "theme": r"(steamdeck-hw-theme|holo-session-selection|jovian-updater-logo-helper)",
    "session": (
        r"(gamescope-[0-9]|gamescope-session-|steamos-manager-|scx-scheds-|galileo-mura-"
        r"|jupiter-hw-support-|holo-polkit-helpers-)"
    ),
    "firmware": r"linux-firmware-",
    "regdb": r"wireless-regdb-",
    "kernel": r"linux-[0-9]",
    "graphics": r"mesa-",
    "board": r"(bc250-|cyan-skillfish-|nct6687d-|etc-gabe-station-bc250\.json)",
    "fonts": r"(dejavu-fonts|freefont-ttf|gyre-fonts|liberation-fonts|noto-fonts|unifont-)",
    "control": r"gabe-control-",
    "branding": r"(portrait|landscape|icon)\.png$",
    "assets": r"(nixos-icons-|breeze-icons-|oxygen-icons-|hicolor-icon-theme-|sound-theme-)",
    "installer": r"systemd-[0-9]+[.0-9]*$",
}


def licences():
    policy = json.loads(Path(__file__).with_name("licences.json").read_text())
    records = policy.get("records") if isinstance(policy, dict) else None
    if not isinstance(records, dict) or set(records) != COMPONENTS.keys() | {"runtime"}:
        raise ValueError("missing or unexpected licence records")
    for name, record in records.items():
        if not isinstance(record, dict) or not all(
            isinstance(record.get(key), str) and record[key].strip()
            for key in ("source", "licence", "evidence", "obligations")
        ):
            raise ValueError(f"incomplete licence record: {name}")
        if record.get("decision") != ("absent" if name == "proton" else "blocked"):
            raise ValueError(f"unsupported redistribution decision: {name}")
    reviewed = policy.get("reviewed")
    if not isinstance(reviewed, dict) or set(reviewed) != {"vm", "bc250"}:
        raise ValueError("missing reviewed inventory")
    for board, hashes in reviewed.items():
        if not isinstance(hashes, dict) or set(hashes) != {
            "bootstrapSha256",
            "outputsSha256",
        }:
            raise ValueError(f"incomplete {board} inventory")
        if not all(
            isinstance(h, str) and re.fullmatch("[0-9a-f]{64}", h)
            for h in hashes.values()
        ):
            raise ValueError(f"invalid {board} inventory hash")
    return policy


def raise_error(error):
    raise error


def scan(paths):
    assets = {}
    account = {
        ".steam",
        "steamapps",
        "userdata",
        "loginusers.vdf",
        "localconfig.vdf",
        "shortcuts.vdf",
        "config.vdf",
        "registry.vdf",
    }
    for path in sorted(paths):
        counts = {"fonts": 0, "artwork": 0, "sounds": 0}
        if path.is_dir():
            entries = os.walk(path, onerror=raise_error)
        else:
            entries = [(None, [], [path.name.partition("-")[2]])]
        for _, dirs, files in entries:
            for name in dirs + files:
                lower = name.lower()
                if lower in account or lower.startswith("ssfn"):
                    raise ValueError(f"possible Steam account data in {path}")
                if lower in {
                    "proton",
                    "wine",
                    "wine64",
                    "dxvk",
                    "vkd3d",
                    "compatibilitytool.vdf",
                }:
                    raise ValueError(f"unexpected compatibility payload in {path}")
                if lower.endswith((".otf", ".ttf", ".ttc", ".woff", ".woff2")):
                    counts["fonts"] += 1
                elif lower.endswith((".png", ".jpg", ".svg", ".gif", ".webp", ".ico")):
                    counts["artwork"] += 1
                elif lower.endswith((".wav", ".ogg", ".oga", ".flac")):
                    counts["sounds"] += 1
        if any(counts.values()):
            assets[str(path)] = counts
    return assets


def inventory(roots):
    closures = {}
    for key, root in roots.items():
        paths = subprocess.check_output(
            ["nix", "path-info", "--recursive", root], text=True
        )
        closures[key] = sorted(paths.splitlines())
        if root not in closures[key]:
            raise ValueError(f"missing {key} closure root")
    sums = [Path(p) for p in closures["installer"] if p.endswith("-SHA256SUMS")]
    if len(sums) != 1:
        raise ValueError("missing or ambiguous installer payload checksums")

    paths = {Path(p) for closure in closures.values() for p in closure}
    outputs = {
        key: sorted(
            str(p) for p in paths if re.match(pattern, p.name.partition("-")[2])
        )
        for key, pattern in COMPONENTS.items()
    }
    hardware = Path(roots["system"]) / "etc/gabe-station/bc250.json"
    board = "bc250" if hardware.exists() else "vm"
    launcher = outputs["bootstrap"] or [
        p for p in outputs["substitutes"] if p.endswith("-steam-unwrapped")
    ]
    if len(launcher) != 1 or outputs["proton"]:
        raise ValueError("unreviewed Steam or Proton payload")
    archive = Path(launcher[0]) / "lib/steam/bootstraplinux_ubuntu12_32.tar.xz"
    # The archive inventory applies only to the exact bytes inspected, not a launcher version.
    with archive.open("rb") as stream:
        bootstrap = hashlib.file_digest(stream, "sha256").hexdigest()
    reviewed = {
        "bootstrapSha256": bootstrap,
        "outputsSha256": hashlib.sha256(
            json.dumps(outputs, sort_keys=True).encode()
        ).hexdigest(),
    }
    return {
        "closures": closures,
        "installerPayload": sums[0].read_text().splitlines(),
        "board": board,
        "hardware": json.loads(hardware.read_text()) if board == "bc250" else {},
        "reviewed": reviewed,
        "outputs": outputs,
        "assets": scan(paths),
    }


def audit(build: Path) -> dict:
    policy = licences()
    roots = {
        key: str((build / key).resolve(strict=True)) for key in ("system", "installer")
    }
    if roots["system"] == roots["installer"]:
        raise ValueError("expected separate console and installer roots")
    findings = inventory(roots)
    board = findings["board"]
    if findings["reviewed"] != policy["reviewed"][board]:
        raise ValueError(f"stale {board} licence inventory: {findings['reviewed']}")

    records = policy["records"]
    return {
        "roots": roots,
        **findings,
        "records": records,
        "blockers": [
            name for name in records if name == "runtime" or findings["outputs"][name]
        ],
    }


def main():
    if len(sys.argv) != 2:
        sys.exit("usage: audit.py BUILD")
    try:
        result = audit(Path(sys.argv[1]))
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        sys.exit(str(error))
    print(json.dumps(result, sort_keys=True, indent=2))
    sys.exit(1 if result["blockers"] else 0)


if __name__ == "__main__":
    main()
