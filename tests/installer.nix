# Installs and repairs a disk from USB media, and checks that no other disk changes.
{
  installerFor,
  keys,
  one,
  pkgs,
  releases,
  run,
  two,
  ...
}:
let
  fixtures = ''
    steam=home/player/.local/share/Steam
    originals=(home/player/save "$steam/userdata/123/config/account" "$steam/steamapps/compatdata/123/pfx/prefix")
    pairing=var/lib/bluetooth/pairing
  '';
  probe = ''
    ${fixtures}
    feed=http://10.0.2.2:8000
    wait_for() {
      local deadline=$((SECONDS + 30))
      until "$@"; do
        if (( SECONDS >= deadline )); then fail "timed out: $*"; return 1; fi
        sleep 0.2
      done
    }

    setup() {
      systemctl start network-online.target
      curl -fsS "$feed/use/setup"
      umask 077
      for path in "''${originals[@]}"; do
        runuser -u player -- curl -fsS --create-dirs -o "/$path" "$feed/$path"
      done
      curl -fsS -o "/$pairing" "$feed/$pairing"
      echo "download $feed/client" > /home/player/simulated-fault
      chmod 0644 /home/player/simulated-fault
      pkill --exact steamwebhelper
      wait_for test -s "/$steam/installed"
      wait_for ready
      runuser -u player -- sh -c 'echo level-two > ~/played'
    }

    verify() {
      wait_for ready
      echo "ready: release $(gabectl status --json | jq -r .release)"
      echo "machine: $(systemd-id128 machine-id)"
      size="$(df --output=size --block-size=1G /storage | tail -n 1)"
      echo "storage: $size GiB"
      [ "$size" -ge 38 ] || fail "storage did not expand"
      command -v nix nix-store nix-daemon && fail "a Nix tool is in the system path"
      ls /nix/store/*/bin/nix 2>/dev/null && fail "a Nix tool is in the store"
      [ ! -e /nix/var/nix/db ] || fail "a Nix database exists"
      for unit in nix-daemon.service nix-daemon.socket; do
        systemctl cat "$unit" 2>/dev/null && fail "$unit exists"
      done
      (cd / && sha256sum --strict --check /sys/firmware/qemu_fw_cfg/by_name/opt/sums/raw)
      for path in "''${originals[@]}" home/player/played; do
        [ "$(stat -c '%a %U' "/$path")" = "600 player" ] || fail "wrong permissions: $path"
      done
      [ "$(stat -c '%a %U' "/$pairing")" = "600 root" ] || fail "wrong pairing permissions"
      runuser -u player -- grep -qx level-two /home/player/played
    }

    stage() {
      systemctl start network-online.target
      curl -fsS "$feed/use/$1"
      gabectl stage
      verify
    }
    confirmed() {
      timeout 200 sh -c 'until systemctl is-active --quiet systemd-bless-boot; do sleep 1; done'
    }

    recovered() {
      wait_for grep -qx safe /run/simulated-hardware
      gabectl status --json | jq -e 'select(.release == "3" and .next == "3" and .previous == "2" and
        .profile == "safe" and .qualification.phase == "failed" and .qualification.attempts == 1 and
        .qualification.reason == "CPU and memory failed" and (.cpu.qualified | not)) | .qualification'
      [ ! -e /run/simulated-load-active ] || fail "the load restarted"
    }

    qualify() {
      if [ ! -e /home/player/qualifying ]; then
        if gabectl qualify; then fail "qualification started without consent"; fi
        touch /home/player/qualifying
        gabectl qualify --confirm
        sleep infinity
      fi
      wait_for test -e /run/simulated-load-active
      gabectl status --json | jq -e '.qualification.phase == "running" and .cpu.active == 8'
      sensors=/run/simulated-sensors.json
      jq '.combinedAnswer = 0' "$sensors" > "$sensors.tmp"
      mv "$sensors.tmp" "$sensors"
      rm /run/simulated-load-hold
      recovered
      gabectl status --json | jq -e '.cpu.powerOffRequired'
      verify
    }
  '';
  inherit (installerFor one) config;
  media = "${config.system.build.image}/${config.image.filePath}";
in
run {
  name = "installer";
  inherit probe;
  packages = [
    pkgs.gnupg
    pkgs.python3
  ];
  script = ''
    # disks <directory>: a target with other data, a small disk, and a console to leave alone.
    disks() {
      new_disk "$1"
      mv "$1/disk.raw" "$1/bystander.raw"
      truncate --size 64G "$1/bystander.raw" "$1/target.raw"
      truncate --size 8G "$1/small.raw"
      echo ", 1G" | sfdisk --quiet --label gpt "$1/target.raw"
      for disk in bystander target small; do
        cp --sparse=always "$1/$disk.raw" "$1/$disk.orig"
      done
      zstd --decompress --sparse --quiet ${media} -o "$1/media.raw"
      chmod 0644 "$1/media.raw"
    }
    # unchanged <directory> <log name> <disk>...
    unchanged() {
      for disk in "''${@:3}"; do
        qemu-img compare -f raw -F raw "$1/$disk.orig" "$1/$disk.raw" || abort "$2" "changed the $disk disk"
      done
    }

    # media <directory> <log name> [<prompt> <reply>]...
    # A reply of @<serial> chooses the number of that disk.
    media() {
      local directory="$1" log="$2" seen=0 reply input vm
      shift 2
      # Without a variable store of its own, the firmware writes to the boot partition of a disk.
      install -m 0644 ${pkgs.OVMF.fd}/FV/OVMF_VARS.fd "$directory/firmware.fd"
      mkfifo "$directory/$log.in"
      exec {input}<> "$directory/$log.in"
      : > "$log.log"
      timeout 300 qemu-system-x86_64 \
        -machine q35,accel=kvm -cpu host -smp 2 -m 2G -display none -monitor none -no-reboot \
        -serial stdio \
        -drive if=pflash,format=raw,readonly=on,file=${pkgs.OVMF.fd}/FV/OVMF_CODE.fd \
        -drive "if=pflash,format=raw,file=$directory/firmware.fd" \
        -drive "if=none,id=target,format=raw,file=$directory/target.raw" \
        -device nvme,drive=target,serial=target \
        -drive "if=none,id=bystander,format=raw,file=$directory/bystander.raw" \
        -device ide-hd,drive=bystander,bus=ide.0,model=Bystander,serial=bystander \
        -drive "if=none,id=small,format=raw,file=$directory/small.raw" \
        -device ide-hd,drive=small,bus=ide.1,model=Small,serial=small \
        -drive "if=none,id=media,format=raw,file=$directory/media.raw" \
        -device qemu-xhci -device usb-storage,drive=media,serial=media,bootindex=0 \
        <&"$input" > "$log.log" &
      vm=$!
      while [ $# -gt 0 ]; do
        until tail -c "+$((seen + 1))" "$log.log" | grep -qaF "$1"; do
          kill -0 "$vm" 2>/dev/null || abort "$log" "stopped before '$1'"
          sleep 0.2
        done
        reply="$2"
        case "$reply" in
          @*) reply="$(tail -c "+$((seen + 1))" "$log.log" | sed -n "s/^ *\([0-9]*\)) .*serial ''${reply#@} .*/\1/p")" ;;
        esac
        seen="$(stat --format %s "$log.log")"
        echo "$reply" >&"$input"
        shift 2
      done
      wait "$vm" || abort "$log" "did not stop"
      refuse "$log" "serial media"
    }

    cancels() {
      disks cancel
      media cancel cancelled \
        "Choice:" 1 "Disk number" @small \
        "Choice:" 1 "Disk number" "" \
        "Choice:" 1 "Disk number" @target "Type ERASE" yes \
        "Choice:" 2 "Disk number" @bystander "Type REPAIR" "" \
        "Choice:" 3
      expect cancelled "does not fit on Small"
      unchanged cancel cancelled bystander target small
    }

    refuses_damaged_media() {
      disks damaged
      # Change one byte of the release. Only the header of its store is unique on the media.
      python3 - ${one.config.system.build.storeImage} damaged/media.raw <<'PYTHON'
    import mmap, sys
    header = open(sys.argv[1], "rb").read(96)
    with open(sys.argv[2], "r+b") as media, mmap.mmap(media.fileno(), 0) as data:
        found = data.find(header)
        assert found > 0 and data.find(header, found + 1) < 0
        data[found + 95] ^= 1
    PYTHON
      media damaged refused "Choice:" 1 "Choice:" 2 "Choice:" 3
      [ "$(grep -c "This media is damaged" refused.log)" = 2 ] || abort refused "accepted a damaged release"
      unchanged damaged refused bystander target small
    }

    # The guest can download the originals only during setup. Keep both sets of hashes on the host.
    prepare_feed() {
      cp -r ${keys}/good key
      chmod -R u=rwX,go= key
      PYTHONPATH=${../release} python3 - <<'PY'
    from pathlib import Path
    from stage import write_feed

    write_feed(Path("${two.config.system.build.release}"), Path("feeds/2"), "vm", "stable", "2", Path("key"))
    write_feed(Path("${(builtins.elemAt releases 2).config.system.build.release}"), Path("feeds/3"), "vm", "stable", "3", Path("key"))
    PY
      mkdir feeds/setup
      (
        cd feeds/setup
        ${fixtures}
        for path in "''${originals[@]}" "$pairing"; do
          mkdir -p "$(dirname "$path")"
          head -c 1024 /dev/urandom > "$path"
        done
        sha256sum "''${originals[@]}" "$pairing"
        echo client > client
        sha256sum client | sed "s|  client$|  $steam/installed|"
        echo level-two | sha256sum | sed 's|  -$|  home/player/played|'
      ) | tee expected.log
      python3 ${./feed.py} 8000 2> server.log &
      server=$!
    }

    # journey <directory> <log> <release> <step> [<QEMU option>...]
    journey() {
      start "$1" "$2" "$4" -fw_cfg name=opt/sums,file=expected.log "''${@:5}"
      completed "$2"
      trace "$1" "$2"
      expect "$2" "ready: release $3"
      expect "$2" "entry: gabe-station_$3.efi"
      refuse "$2" "saves written"
      grep -oE 'machine: [0-9a-f]{32}' "$2.log" | sort -u | cmp - machine || abort "$2" "machine ID changed"
      sfdisk --json "$1/disk.raw" | jq '.partitiontable.partitions[3] | del(.node)' | cmp - storage || abort "$2" "storage changed"
    }

    installs_and_repairs() {
      disks install
      prepare_feed
      media install installed "Choice:" 1 "Disk number" @target "Type ERASE" ERASE "press Enter" ""
      unchanged install installed bystander small

      mkdir vm
      ln install/target.raw vm/disk.raw
      start vm first 'setup; verify' -fw_cfg name=opt/sums,file=expected.log -no-reboot
      completed first
      expect first "ready: release 1"
      expect first "saves written"
      expect server "sent /setup/client"
      mv feeds/setup originals
      grep -oE 'machine: [0-9a-f]{32}' first.log > machine
      sfdisk --json vm/disk.raw | jq '.partitiontable.partitions[3] | del(.node)' > storage

      journey vm stage-two 1 'verify; stage 2'
      expect stage-two "staged 2"
      journey vm stage-three 2 'verify; confirmed; stage 3'
      expect stage-three "release 2 is confirmed"
      expect stage-three "staged 3"
      kill "$server"
      journey vm confirmed 3 'verify; confirmed' -nic none
      expect confirmed "release 3 is confirmed"
      [ "$(sfdisk --part-label vm/disk.raw 2)" = store_3 ]
      [ "$(sfdisk --part-label vm/disk.raw 3)" = store_2 ]
      expect confirmed "entry: gabe-station_2.efi"

      journey vm fault 3 'verify; qualify' -nic none -fw_cfg name=opt/hold,string=yes
      expect fault "gabectl qualify --confirm"
      journey vm cold 3 'verify; recovered; gabectl status --json | jq -e ".cpu.active == 6"' -nic none
      for log in fault cold; do
        diff <(grep '^entry:' confirmed.log) <(grep '^entry:' "$log.log") || abort "$log" "changed boot entries"
      done

      # QEMU has stopped. Only damage the installed target, never the backup.
      cp --sparse=always vm/disk.raw backup.raw
      qemu-img compare -f raw -F raw backup.raw vm/disk.raw || abort cold "backup differs"
      mkdir restore
      cp vm/{board-uuid,saves} restore/
      cp --sparse=always backup.raw restore/disk.raw
      journey restore restored 3 'verify; recovered' -nic none

      for partition in 0 1 2; do
        dd if=/dev/urandom of=vm/disk.raw bs=1M count=8 oflag=seek_bytes seek="$(offset vm $partition)" conv=notrunc status=none
      done
      media install repaired "Choice:" 2 "Disk number" @target "Type REPAIR" REPAIR "press Enter" ""
      unchanged install repaired bystander small
      journey vm offline 1 verify -nic none
    }

    cancels & one=$!
    refuses_damaged_media & two=$!
    installs_and_repairs & three=$!
    wait $one
    wait $two
    wait $three
  '';
}
