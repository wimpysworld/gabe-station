"""Register the Control Centre in each account before Steam starts."""

import fcntl
import os
import sys
import tempfile
import zlib
from pathlib import Path

import vdf

NAME = "Gabe Station Control Centre"
EXE = Path("/run/current-system/sw/bin/gabe-control")
QUOTED = f'"{EXE}"'
APP_ID = zlib.crc32((QUOTED + NAME).encode()) | 0x80000000


def install(path, data, replace=False):
    with tempfile.NamedTemporaryFile(dir=path.parent) as tmp:
        tmp.write(data)
        tmp.flush()
        os.fsync(tmp.fileno())
        if replace:
            os.replace(tmp.name, path)
        else:
            os.link(tmp.name, path)


def artwork(grid, stem, image):
    existing = next(grid.glob(f"{stem}.*"), None)
    if existing is not None:
        return existing
    path = grid / f"{stem}.png"
    install(path, Path(image).read_bytes())
    return path


def register(path, source=None):
    if source is None:
        root = {"shortcuts": {}}
    else:
        fcntl.flock(source, fcntl.LOCK_EX | fcntl.LOCK_NB)
        original = source.read()
        root = vdf.binary_loads(original, merge_duplicate_keys=False)
        # The parser can silently replace invalid text or drop duplicate keys.
        if vdf.binary_dumps(root) != original:
            raise ValueError("lossy VDF")

    entries = root["shortcuts"]
    owned = None
    ids = set()
    for index, entry in entries.items():
        fields = {key.lower(): value for key, value in entry.items()}
        if (
            not index.isdecimal()
            or len(fields) != len(entry)
            or type(fields["appid"]) is not int
        ):
            raise ValueError("invalid shortcut")
        app_id = fields["appid"] & 0xFFFFFFFF
        if app_id in ids:
            raise ValueError("duplicate shortcut ID")
        ids.add(app_id)
        if fields["exe"].strip('"') == str(EXE):
            if owned is not None:
                raise ValueError("duplicate Control Centre")
            owned = app_id

    if owned is None and APP_ID in ids:
        raise ValueError("shortcut ID in use")
    app_id = APP_ID if owned is None else owned
    grid = path.parent / "grid"
    grid.mkdir(exist_ok=True)
    portrait, landscape, icon = sys.argv[1:]
    artwork(grid, f"{app_id}p", portrait)
    artwork(grid, app_id, landscape)
    icon = artwork(grid, f"{app_id}_icon", icon)

    if owned is None:
        index = max(map(int, entries), default=-1) + 1
        entries[str(index)] = {
            # Steam stores a signed int32 but names the artwork with the unsigned ID.
            "appid": APP_ID - 2**32,
            "AppName": NAME,
            "Exe": QUOTED,
            "StartDir": f'"{EXE.parent}"',
            "icon": str(icon),
            "ShortcutPath": "",
            "LaunchOptions": "",
            "IsHidden": 0,
            "AllowDesktopConfig": 1,
            "AllowOverlay": 1,
            "OpenVR": 0,
            "Devkit": 0,
            "DevkitGameID": "",
            "DevkitOverrideAppID": 0,
            "LastPlayTime": 0,
            "FlatpakAppID": "",
            "tags": {},
        }
        if source is not None and not os.path.samestat(
            os.fstat(source.fileno()), path.stat()
        ):
            raise ValueError("shortcuts changed")
        install(path, vdf.binary_dumps(root), replace=source is not None)


for account in (Path.home() / ".local/share/Steam/userdata").glob("*"):
    if not account.name.isdecimal() or not account.is_dir(follow_symlinks=False):
        continue
    try:
        config = account / "config"
        if config.is_symlink() or (config / "grid").is_symlink():
            continue
        config.mkdir(exist_ok=True)
        path = config / "shortcuts.vdf"
        if not path.exists(follow_symlinks=False):
            register(path)
        elif path.is_file(follow_symlinks=False):
            with path.open("rb") as source:
                register(path, source)
    except Exception as error:  # noqa: BLE001 - A broken file must not block the next account.
        print(f"Skipping a Steam shortcut: {type(error).__name__}", file=sys.stderr)
