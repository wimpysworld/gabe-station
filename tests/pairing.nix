# Evidence for docs/updates.md: an interrupted update must never leave a boot entry that cannot
# find its own store.
{
  pkgs,
  release,
  run,
  ...
}:
let
  probe = ''
    mkdir -p /run/gabe-station/esp
    ln -s "/dev/$(lsblk --noheadings --output PKNAME "$(findmnt --noheadings --output SOURCE /storage)")" /run/gabe-station/disk
    mount /dev/disk/by-partlabel/esp /run/gabe-station/esp
    systemctl start network-online.target

    sysupdate() { SYSTEMD_LOG_TARGET=console /run/current-system/systemd/lib/systemd/systemd-sysupdate --verify=no --definitions=/etc/gabe-station/update/all "$@" 2>&1; }
    # Removes the kernel of every other release first, so that no boot entry outlives its store.
    # A failed update can leave partial data that only a vacuum clears.
    update() {
      sysupdate --definitions=/etc/gabe-station/update/kernel --instances-max=1 vacuum
      sysupdate update "$1" || { sysupdate vacuum; sysupdate update "$1"; }
    }
    cut() { sync; echo "cut the power"; sleep infinity; }
  '';
  releases = map (version: release version probe) [
    "1"
    "2"
    "3"
  ];
  one = builtins.elemAt releases 0;
  two = builtins.elemAt releases 1;
in
run {
  name = "pairing";
  inherit one two;
  packages = [ pkgs.python3 ];
  script = ''
    mkdir feed
    ${pkgs.lib.concatMapStrings (
      { config, ... }:
      ''
        ln -s ${config.system.build.release}/* feed/
      ''
    ) (pkgs.lib.tail releases)}
    (cd feed && sha256sum * > SHA256SUMS)
    python3 -m http.server --directory feed 8000 > /dev/null 2>&1 &

    # trace <directory> <log name>: adds the slots and boot entries after a boot to its log.
    trace() {
      {
        sfdisk --json "$1/disk.raw" | jq -r '.partitiontable.partitions[1,2] | "slot: \(.name) \(.type)"'
        mdir -b -a -i "$(esp "$1")" ::/EFI/Linux | sed 's|.*/|entry: |' | sort
      } | tee -a "$2.log"
    }
    # step <directory> <release that must start> <log name> <script>
    step() {
      start "$1" "$3" "$4"
      trace "$1" "$3"
      expect "$3" "simulated session started: release $2"
    }

    both_directions() {
      new_disk normal
      step normal 1 a-to-b "update 2"
      step normal 2 b-to-a "update 3"
      step normal 3 back-in-a true
    }

    # A read-only boot partition stops sysupdate where a power cut could.
    interrupted() {
      new_disk cut
      step cut 1 store-staged "mount -o remount,ro /run/gabe-station/esp; sysupdate acquire 2 || cut"
      step cut 1 both-staged "sysupdate vacuum; sysupdate acquire 2; cut"
      step cut 1 store-published "mount -o remount,ro /run/gabe-station/esp; sysupdate update 2 || cut"
      step cut 1 resumed "update 2"
      step cut 2 finished true
    }

    # Release 1 runs again after a rollback, and release 2 is still the newest boot entry.
    after_rollback() {
      new_disk back
      install_two back
      boot back 1 retired "sysupdate --definitions=/etc/gabe-station/update/kernel --instances-max=1 vacuum; mount -o remount,ro /run/gabe-station/esp; sysupdate update 3 || cut"
      trace back retired
      mdel -i "$(esp back)" ::/loader/loader.conf
      step back 1 retried "update 3"
      step back 3 replaced true
    }

    both_directions & one=$!
    interrupted & two=$!
    after_rollback & three=$!
    wait $one
    wait $two
    wait $three
  '';
}
