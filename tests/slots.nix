# Boots two releases from one disk, then checks that a swapped store is refused.
{
  pkgs,
  host,
  vmRunner,
}:
let
  release =
    version:
    host.extendModules {
      modules = [
        {
          system.image.version = version;

          # Runs after the session, reports on the running system and powers off.
          systemd.services.probe = {
            wantedBy = [ "multi-user.target" ];
            after = [ "simulated-session.service" ];
            path = [ "/run/current-system/sw" ];
            serviceConfig.StandardOutput = "journal+console";
            script = ''
              fail() { echo "probe failed: $1"; }
              touch /nix/store/probe 2>/dev/null && fail "the store is writable"
              command -v nix nix-store nix-daemon && fail "a Nix tool is in the system path"
              ls /nix/store/*/bin/nix 2>/dev/null && fail "a Nix tool is in the store"
              [ -e /nix/var/nix/db ] && fail "a Nix database exists"
              for unit in nix-daemon.service nix-daemon.socket; do
                systemctl cat "$unit" 2>/dev/null && fail "$unit exists"
              done
              echo "probe finished: $(readlink -f /run/current-system)"
              systemctl poweroff
            '';
          };
        }
      ];
    };

  one = release "1";
  two = release "2";
in
pkgs.runCommand "gabe-station-slots"
  {
    nativeBuildInputs = [
      (vmRunner one)
      pkgs.jq
      pkgs.mtools
      pkgs.util-linux
      pkgs.zstd
    ];
    requiredSystemFeatures = [ "kvm" ];
  }
  ''
    disk=vm/disk.raw
    mkdir vm
    zstd --decompress --sparse --quiet ${one.config.system.build.image}/${one.config.image.filePath} -o "$disk"
    chmod 0644 "$disk"

    start() { sfdisk --json "$disk" | jq ".partitiontable.partitions[$1].start"; }
    esp="$disk@@$(( $(start 0) * 512 ))"
    write_slot() { dd if="$2" of="$disk" bs=1M oflag=seek_bytes seek=$(( $(start "$1") * 512 )) conv=notrunc status=none; }

    boot() {
      echo "default $1" > loader.conf
      : > vm/serial.log
      mcopy -o -i "$esp" loader.conf ::/loader/loader.conf
      timeout 120 gabe-station-vm vm < /dev/null > /dev/null &
      vm=$!
      # A refused store never powers off, so stop at the message instead.
      while kill -0 "$vm" 2>/dev/null && ! grep -q "store mismatch" vm/serial.log; do sleep 1; done
      sleep 2
      kill "$vm" 2>/dev/null || true
      wait "$vm" || true
      cp vm/serial.log "$2.log"
    }
    expect() { grep -qF "$2" "$1.log" || { cat "$1.log"; echo "FAIL: $1 has no '$2'"; exit 1; }; }
    refuse() { ! grep -F "$2" "$1.log" || { cat "$1.log"; echo "FAIL: $1 has '$2'"; exit 1; }; }

    # Install release 2 in slot B, next to release 1 in slot A.
    write_slot 2 ${two.config.system.build.storeImage}
    sfdisk --quiet --part-label "$disk" 3 store_2
    mcopy -i "$esp" ${two.config.system.build.uki}/*.efi ::/EFI/Linux/
    mmd -i "$esp" ::/loader

    boot gabe-station_1.efi slot-a
    expect slot-a "simulated session started: release 1"
    expect slot-a "probe finished: ${one.config.system.build.toplevel}"
    refuse slot-a "probe failed"

    boot gabe-station_2.efi slot-b
    expect slot-b "simulated session started: release 2"
    expect slot-b "probe finished: ${two.config.system.build.toplevel}"
    refuse slot-b "probe failed"

    # Slot A keeps its label but now holds the store of release 2.
    write_slot 1 ${two.config.system.build.storeImage}
    boot gabe-station_1.efi mismatch
    expect mismatch "store mismatch"
    refuse mismatch "simulated session started"

    mkdir $out
    cp *.log $out/
  ''
