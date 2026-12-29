"""Exercise the packaged helper without access to a player's Steam home."""

import fcntl
import os
import struct
import subprocess
import sys
import tempfile
from pathlib import Path

import vdf


def run():
    subprocess.run(
        [sys.argv[1]], env={**os.environ, "HOME": home}, check=True, timeout=10
    )


def populate(account, entries):
    path = userdata / account / "config/shortcuts.vdf"
    path.parent.mkdir(parents=True)
    path.write_bytes(vdf.binary_dumps({"shortcuts": entries}))
    return path


with tempfile.TemporaryDirectory() as home:
    userdata = Path(home) / ".local/share/Steam/userdata"
    run()
    assert not userdata.exists()

    player = {
        "appid": -17,
        "AppName": "Gabe Station Control Centre",
        "Exe": '"/other/game"',
        "tags": {"0": "Favourites"},
        "unknown": vdf.UINT_64(2**60),
    }
    first = populate("123", {"0": player})
    second = populate("456", {"3": player})
    original = first.read_bytes()
    # A live client need not hold a file lock.
    comm = Path("/proc/self/comm")
    comm.write_text("steam")
    run()
    comm.write_text("python3")
    assert first.read_bytes() == original

    with first.open("rb") as locked:
        fcntl.flock(locked, fcntl.LOCK_EX)
        run()
        assert first.read_bytes() == original
        assert not (first.parent / "grid").exists()
        assert len(vdf.binary_loads(second.read_bytes())["shortcuts"]) == 2

    run()
    saved = [path.read_bytes() for path in (first, second)]
    run()
    for path, before in zip((first, second), saved):
        assert path.read_bytes() == before and b"/nix/store/" not in before
        other, shortcut = vdf.binary_loads(before)["shortcuts"].values()
        assert vdf.binary_dumps(other) == vdf.binary_dumps(player)
        assert shortcut["AppName"] == player["AppName"]
        assert shortcut["Exe"] == '"/run/current-system/sw/bin/gabe-control"'
        assert shortcut["StartDir"] == '"/run/current-system/sw/bin"'
        assert shortcut["LaunchOptions"] == ""
        assert shortcut["appid"] == -1537515231
        grid = path.parent / "grid"
        assert Path(shortcut["icon"]) == grid / "2757452065_icon.png"
        assert Path(shortcut["icon"]).is_file()
        for name in ("2757452065p.png", "2757452065.png"):
            width, height = struct.unpack(">II", (grid / name).read_bytes()[16:24])
            assert (width < height) == name.endswith("p.png")

    custom = populate(
        "789",
        {
            "0": {
                "AppID": -42,
                "appname": "My settings",
                "exe": "/run/current-system/sw/bin/gabe-control",
                "LastPlayTime": 456,
                "tags": {"0": "Utilities"},
            }
        },
    )
    grid = custom.parent / "grid"
    grid.mkdir()
    cover = grid / "4294967254p.jpg"
    cover.write_bytes(b"custom")
    conflict = populate("888", {"0": {**player, "appid": -1537515231}})
    invalid = populate("999", {})
    invalid.write_bytes(b"truncated")
    lossy = populate("777", {"0": player})
    lossy.write_bytes(original.replace(b"game", b"\xff"))
    fresh = userdata / "111"
    fresh.mkdir()
    unchanged = {
        path: path.read_bytes() for path in (custom, cover, conflict, invalid, lossy)
    }
    run()
    for path, before in unchanged.items():
        assert path.read_bytes() == before
    assert not cover.with_suffix(".png").exists()
    assert (grid / "4294967254.png").is_file()
    assert (fresh / "config/shortcuts.vdf").is_file()
    assert (fresh / "config/grid/2757452065p.png").is_file()
