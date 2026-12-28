# Checks that player data survives reboots and slot changes, and that unsafe storage is refused.
{ run, ... }:
let
  probe = ''
    private="/var/lib/alsa /var/lib/bluetooth /etc/NetworkManager/system-connections
      /storage/system/profiles /storage/system/swap /storage/system/updates"

    if [ ! -e /home/player/save ]; then
      echo "fixtures written"
      runuser -u player -- sh -c 'umask 077; mkdir -p ~/.local/share/Steam/steamapps/compatdata; echo save > ~/save; echo prefix > ~/.local/share/Steam/steamapps/compatdata/prefix'
      for directory in $private; do
        (umask 077; echo secret > "$directory/fixture")
      done
      timedatectl set-timezone Europe/London
      until readlink /storage/system/localtime | grep -q London; do sleep 0.5; done
    fi

    for directory in $private; do
      runuser -u player -- touch "$directory/player" 2>/dev/null && fail "the player can write to $directory"
      runuser -u player -- cat "$directory/fixture" 2>/dev/null && fail "the player can read $directory"
    done
    runuser -u player -- touch /storage/player 2>/dev/null && fail "the player can write to /storage"

    [ -e /etc/scratch ] && fail "generated configuration survived a reboot"
    touch /etc/scratch

    echo "state: $(find /home/player/save /home/player/.local $private -printf '%m %U %G %p\n' | sort | sha256sum) $(find /home/player/save /home/player/.local $private -type f -exec sha256sum {} + | sort | sha256sum)"
    echo "zone: $(readlink /etc/localtime)"
    echo "machine: $(systemd-id128 machine-id)"
    echo "size: $(df --output=size --block-size=1G /storage | tail -n 1 | tr -d ' ') GiB"
  '';
in
run {
  name = "storage";
  inherit probe;
  script = ''
    same() { [ "$(grep -o "$3: .*" "$1.log")" = "$(grep -o "$3: .*" "$2.log")" ] || abort "$2" "changed the $3 line of $1"; }

    storage_file() { debugfs -w -R "$1" "large/disk.raw?offset=$(offset large 3)" 2>/dev/null; }
    set_format() {
      echo "$1" > format
      storage_file "rm system/format"
      storage_file "write format system/format"
    }

    persists() {
      new_disk large
      install_two large
      truncate --size 128G large/disk.raw

      boot large 1 first
      completed first
      expect first "fixtures written"
      expect first "zoneinfo/Europe/London"
      expect first "size: 102 GiB"
      sfdisk --dump large/disk.raw > expanded

      for step in "1 reboot" "2 other-slot" "1 back-again"; do
        set -- $step
        boot large "$1" "$2"
        completed "$2"
        expect "$2" "session started: release $1"
        refuse "$2" "fixtures written"
        same first "$2" state
        same first "$2" machine
        same first "$2" zone
        same first "$2" size
        sfdisk --dump large/disk.raw | cmp - expanded || abort "$2" "changed the partition table"
      done

      # A later release has migrated the data to a layout that release 1 does not know.
      set_format 2
      boot large 1 newer-format
      expect newer-format "storage refused"
      refuse newer-format "session started"
      [ "$(storage_file "cat system/format")" = 2 ] || abort newer-format "changed the layout version"

      # The refusal must leave the data as it was.
      set_format 1
      boot large 1 after-refusal
      completed after-refusal
      refuse after-refusal "fixtures written"
      same first after-refusal state
      same first after-refusal machine
    }

    keeps_small_disk() {
      new_disk small
      sfdisk --dump small/disk.raw > original
      boot small 1 small-disk
      completed small-disk
      sfdisk --dump small/disk.raw | cmp - original || abort small-disk "changed the partition table"
    }

    refuses_missing_storage() {
      new_disk missing
      sfdisk --quiet --delete missing/disk.raw 4
      boot missing 1 missing-storage
      expect missing-storage "emergency mode"
      refuse missing-storage "session started"
    }

    persists & one=$!
    keeps_small_disk & two=$!
    refuses_missing_storage & three=$!
    wait $one
    wait $two
    wait $three
  '';
}
