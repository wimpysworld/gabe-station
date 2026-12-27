# Boots two releases from one disk, then checks that a swapped store is refused.
{ release, run, ... }:
let
  probe = ''
    touch /nix/store/probe 2>/dev/null && fail "the store is writable"
    command -v nix nix-store nix-daemon && fail "a Nix tool is in the system path"
    ls /nix/store/*/bin/nix 2>/dev/null && fail "a Nix tool is in the store"
    [ -e /nix/var/nix/db ] && fail "a Nix database exists"
    for unit in nix-daemon.service nix-daemon.socket; do
      systemctl cat "$unit" 2>/dev/null && fail "$unit exists"
    done
  '';
  one = release "1" probe;
  two = release "2" probe;
in
run {
  name = "slots";
  inherit one two;
  script = ''
    new_disk vm
    install_two vm

    boot vm 1 slot-a
    completed slot-a
    expect slot-a "simulated session started: release 1"
    expect slot-a "probe finished: ${one.config.system.build.toplevel}"

    boot vm 2 slot-b
    completed slot-b
    expect slot-b "simulated session started: release 2"
    expect slot-b "probe finished: ${two.config.system.build.toplevel}"

    # Slot A keeps its label but now holds the store of release 2.
    write_slot vm 1 ${two.config.system.build.storeImage}
    boot vm 1 mismatch
    expect mismatch "store mismatch"
    refuse mismatch "simulated session started"
  '';
}
