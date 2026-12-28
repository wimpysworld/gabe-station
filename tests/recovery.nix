# Cuts the power during each stage of an update, in both directions between the slots.
# After each cut, a complete release starts, the saves are intact, and a new request continues.
{
  keys,
  pkgs,
  release,
  run,
  ...
}:
let
  probe = ''
    systemctl start network-online.target
    feed() { curl --silent --fail "http://10.0.2.2:8000/$1"; }
    cut() { echo "cut the power"; sleep infinity; }
    # stage <release> <expected result>
    stage() {
      systemctl start gabe-station-update@stage || true
      state="$(cat /run/gabe-station/state)"
      [ "$state" = "$2 $1" ] || fail "the update gave '$state' instead of '$2 $1'"
    }
    # cut_at <suffix of the file> <per cent>: cuts the power when so much of the file has arrived.
    cut_at() {
      feed "stall/$1/$2"
      systemctl start --no-block gabe-station-update@stage
      until feed stalled; do sleep 0.2; done
      # Let the console write what has arrived.
      sleep 2
      cut
    }
    # fill_boot <release>: updates while the boot partition is full, and then with space again.
    fill_boot() {
      mkdir /run/check
      mount /dev/disk/by-partlabel/esp /run/check
      cat /dev/zero > /run/check/full 2> /dev/null || sync
      stage "$1" failed
      rm /run/check/full
      umount /run/check
      stage "$1" staged
      cut
    }
    # The player uses all the space that the storage partition gives them.
    fill_storage() { runuser -u player -- sh -c 'cat /dev/zero > ~/full' 2> /dev/null || cut; }
    confirmed() {
      while [ "$(systemctl is-active systemd-bless-boot || true)" != active ]; do sleep 1; done
      cut
    }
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
  name = "recovery";
  inherit one two;
  packages = [
    pkgs.gnupg
    pkgs.python3
    pkgs.socat
  ];
  script = ''
    cp -r ${keys}/good key
    chmod -R u=rwX,go= key
    ${pkgs.lib.concatMapStrings (
      { config, ... }:
      let
        feed = "feeds/${config.system.image.version}";
      in
      ''
        mkdir -p ${feed}
        ln -s ${config.system.build.release}/* ${feed}/
        (cd ${feed} && sha256sum * > SHA256SUMS)
        GNUPGHOME=$PWD/key gpg --batch --detach-sign --output ${feed}/SHA256SUMS.gpg ${feed}/SHA256SUMS
      ''
    ) (pkgs.lib.tail releases)}

    # matrix <directory> <running release> <new release> <port of its own feed server>
    matrix() {
      local from="$2" to="$3" port="$4" files
      python3 ${./feed.py} "$port" 2> "$1/server.txt" &

      # step <directory> <name> <release that must start> <boot entries after the cut> <script>
      step() {
        start "$1" "$1-$2" "feed use/$to; $5" \
          -nic "user,host=10.0.2.3,dns=10.0.2.4,guestfwd=tcp:10.0.2.2:8000-cmd:socat - TCP:127.0.0.1:$port"
        expect "$1-$2" "simulated session started: release $3"
        expect "$1-$2" "cut the power"
        refuse "$1-$2" "probe failed"
        trace "$1" "$1-$2"
        files="$(sed -n 's/^entry: \(gabe-station_\)/\1/p' "$1-$2.log" | tr '\n' ' ')"
        [ "$files" = "$4 " ] || abort "$1-$2" "left the boot entries $files"
      }
      local old="gabe-station_$from" new="gabe-station_$to"
      step "$1" download "$from" "$old.efi" "cut_at store 50"
      step "$1" store-complete "$from" "$old.efi" "cut_at efi 0"
      step "$1" kernel "$from" "$old.efi" "cut_at efi 50"
      step "$1" full-boot-partition "$from" "$old.efi $new+3-0.efi" "fill_boot $to"
      step "$1" first-start "$to" "$old.efi $new+2-1.efi" fill_storage
      step "$1" confirmed "$to" "$old.efi $new.efi" confirmed
      step "$1" finished "$to" "$old.efi $new.efi" "stage $to current; cut"
    }

    new_disk a-to-b
    new_disk b-to-a
    install_two b-to-a
    matrix a-to-b 1 2 8001 & one=$!
    matrix b-to-a 2 3 8002 & two=$!
    wait $one
    wait $two
  '';
}
