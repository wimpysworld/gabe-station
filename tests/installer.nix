# Installs and repairs a disk from USB media, and checks that no other disk changes.
{
  installerFor,
  pkgs,
  release,
  run,
  ...
}:
let
  one = release "1" ''
    if [ ! -e /home/player/save ]; then
      echo "fixtures written"
      runuser -u player -- sh -c 'umask 077; echo save > ~/save'
      (umask 077; echo secret > /var/lib/bluetooth/pairing)
    fi
    echo "state: $(stat --format '%a %U' /home/player/save /var/lib/bluetooth/pairing | tr '\n' ' ') $(cat /home/player/save /var/lib/bluetooth/pairing | sha256sum) $(systemd-id128 machine-id)"
  '';
  inherit (installerFor one) config;
  media = "${config.system.build.image}/${config.image.filePath}";
in
run {
  name = "installer";
  inherit one;
  packages = [ pkgs.python3 ];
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

    installs_and_repairs() {
      disks install
      media install installed "Choice:" 1 "Disk number" @target "Type ERASE" ERASE "press Enter" ""
      unchanged install installed bystander small

      mkdir vm
      ln install/target.raw vm/disk.raw
      start vm first
      completed first
      expect first "fixtures written"
      storage="$(sfdisk --json vm/disk.raw | jq --compact-output '.partitiontable.partitions[3]')"

      # Neither slot starts after this damage.
      for partition in 0 1 2; do
        dd if=/dev/urandom of=vm/disk.raw bs=1M count=8 oflag=seek_bytes seek="$(offset vm $partition)" conv=notrunc status=none
      done
      media install repaired "Choice:" 2 "Disk number" @target "Type REPAIR" REPAIR "press Enter" ""
      unchanged install repaired bystander small
      [ "$(sfdisk --json vm/disk.raw | jq --compact-output '.partitiontable.partitions[3]')" = "$storage" ] ||
        abort repaired "changed the storage partition"

      start vm second
      completed second
      refuse second "fixtures written"
      [ "$(grep -o "state: .*" first.log)" = "$(grep -o "state: .*" second.log)" ] || abort second "changed the player data"
    }

    cancels & one=$!
    refuses_damaged_media & two=$!
    installs_and_repairs & three=$!
    wait $one
    wait $two
    wait $three
  '';
}
