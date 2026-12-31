# Requests updates from good and bad feeds. Only a signed, newer release for this board is staged.
{
  keys,
  one,
  pkgs,
  releases,
  run,
  two,
  ...
}:
let
  # The key that release 1 refuses becomes the replacement signing key.
  replacement = pkgs.runCommand "replacement.gpg" { nativeBuildInputs = [ pkgs.gnupg ]; } ''
    cp -r ${keys}/wrong key
    chmod -R u=rwX,go= key
    GNUPGHOME=$PWD/key gpg --batch --export > $out
  '';
  overlap = pkgs.concatText "overlap.gpg" [
    keys.public
    replacement
  ];
  noted = two.extendModules {
    modules = [
      {
        gabeStation.update.notes = pkgs.writeText "notes.txt" ''
          Fixes a crash when leaving a game.
          Restores controller input after sleep.
        '';
      }
    ];
  };
  withKeyring =
    release: keyring:
    (release.extendModules {
      modules = [ { gabeStation.update.keyring = pkgs.lib.mkForce keyring; } ];
    }).config.system.build.release;

  probe = ''
    systemctl start network-online.target

    published() {
      mkdir -p /run/check
      mount -o ro /dev/disk/by-partlabel/esp /run/check
      (cd /run/check/EFI/Linux && echo *.efi)
      umount /run/check
    }
    # request <check or stage> <feed> <expected state>
    request() {
      curl --silent "http://10.0.2.2:8000/use/$2"
      systemctl start "gabe-station-update@$1" || true
      state="$(cat /run/gabe-station/state)"
      echo "request: $1 $2: $state"
      [ "$state" = "$3" ] || fail "$2 gave '$state' instead of '$3'"
    }
    # reject <feed> <expected state> [<expected boot entries>]
    reject() {
      request stage "$1" "$2"
      [ "$(published)" = "''${3-gabe-station_1.efi}" ] || fail "$1 published $(published)"
    }
    confirmed() {
      timeout 200 sh -c 'until systemctl is-active --quiet systemd-bless-boot; do sleep 1; done'
    }

    notes() {
      gabectl status --json | jq -e --arg field "$1" \
        '.[$field] == "Fixes a crash when leaving a game.\nRestores controller input after sleep."' ||
        fail "wrong $1"
    }
    check_notes() {
      request check overlap "available 2"
      notes updateNotes
      for feed in altered untrusted mismatch invalid; do
        request check "$feed" "available 2"
        gabectl status --json | jq -e '.updateNotes == null' || fail "trusted $feed notes"
      done
      request stage overlap "staged 2"
      notes updateNotes
    }

    rejects_then_stages() {
      reject missing offline
      reject unsigned refused
      reject other-board "current 1"
      reject other-channel "current 1"
      reject older "current 1"
      reject damaged "failed 2"

      request check good "available 2"
      systemctl start --no-block gabe-station-update@stage
      until [ "$(cat /run/gabe-station/state)" = "staged 2" ]; do
        systemctl show --property StatusText gabe-station-update@stage
        sleep 0.2
      done > /run/progress
      grep -q "% complete" /run/progress || fail "no progress was reported"
      request stage good "staged 2"
      request check good "staged 2"
    }
  '';
  name = "gabe-station-vm-stable";
in
run {
  name = "update";
  inherit probe;
  packages = [
    pkgs.gnupg
    pkgs.python3
  ];
  script = ''
    cp -r ${keys} keys
    chmod -R u=rwX,go= keys
    export PYTHONPATH=${../release}
    python3 ${./release.py} "$PWD/keys"
    # sign <feed> <key>
    sign() { GNUPGHOME=$PWD/keys/$2 gpg --batch --detach-sign --output "feeds/$1/SHA256SUMS.gpg" "feeds/$1/SHA256SUMS"; }
    sums() { (cd "feeds/$1" && sha256sum ${name}* > SHA256SUMS); }

    mkdir -p feeds/{good,unsigned,wrong-key,other-board,other-channel,older,newer,damaged}
    ln -s ${two.config.system.build.release}/* feeds/good/
    sums good
    cp -P feeds/good/* feeds/unsigned/
    cp -P feeds/good/* feeds/wrong-key/
    sign good good
    sign wrong-key wrong

    # Genuine lists that a mirror serves to the wrong board or channel.
    for part in store efi; do
      ln -s ../good/${name}_2.$part feeds/other-board/gabe-station-bc250-stable_2.$part
      ln -s ../good/${name}_2.$part feeds/other-channel/gabe-station-vm-testing_2.$part
    done
    for feed in other-board other-channel; do
      (cd "feeds/$feed" && sha256sum *.* > SHA256SUMS)
      sign "$feed" good
    done

    for part in store efi; do
      echo old > feeds/older/${name}_0.9.$part
      echo new > feeds/newer/${name}_4.$part
    done
    sums older
    sums newer
    sign older good
    sign newer good

    # The list is genuine, but one byte of the store changed on the way.
    cp -P feeds/good/* feeds/damaged/
    rm feeds/damaged/*.store
    cp --no-preserve=mode ${two.config.system.build.storeImage} feeds/damaged/${name}_2.store
    printf 'X' | dd of=feeds/damaged/${name}_2.store bs=1 seek=1M conv=notrunc status=none

    python3 ${./feed.py} 8000 2> server.log &

    new_disk vm
    start vm staged rejects_then_stages
    completed staged
    [ "$(grep -c "sent /good/.*store" server.log)" = 1 ] || abort staged "downloaded a staged release again"
    cmp --bytes "$(stat --format %s ${one.config.system.build.storeImage})" --ignore-initial "$(offset vm 1):0" \
      vm/disk.raw ${one.config.system.build.storeImage} || abort staged "changed the running slot"

    # Release 2 is on trial, so it must not replace release 1.
    start vm updated 'request stage older "current 2"; request stage newer "unconfirmed 2"'
    completed updated
    expect updated "session started: release 2"

    # Release 2 has no attempts left. The console must not download it again.
    mren -i "$(esp vm)" "::/EFI/Linux/gabe-station_2+2-1.efi" "gabe-station_2+0-3.efi"
    start vm rejected 'request stage good "rejected 2"'
    completed rejected
    expect rejected "session started: release 1"

    # The free slot is smaller than the store.
    new_disk small
    echo "size=200M" | sfdisk --quiet --no-reread -N 3 small/disk.raw
    start small too-small 'reject good "failed 2"'
    completed too-small

    # Only this disk runs the releases with different keyrings.
    python3 - <<'PY'
    from pathlib import Path
    from stage import write_feed

    feeds = Path.cwd() / "feeds"
    keys = Path.cwd() / "keys"
    write_feed(Path("${withKeyring noted overlap}"), feeds / "overlap", "vm", "stable", "2", keys / "good")
    write_feed(Path("${withKeyring (builtins.elemAt releases 2) replacement}"), feeds / "replacement", "vm", "stable", "3", keys / "wrong")
    PY

    for feed in overlap altered untrusted mismatch invalid; do
      mkdir -p "feeds/$feed/metadata"
      if [ "$feed" != overlap ]; then
        (cd "feeds/$feed" && ln -s ../overlap/{SHA256SUMS*,${name}_2.*} .)
      fi
      filter=.
      key=good
      case "$feed" in
        mismatch) filter='.version = "3"' ;;
        untrusted) key=wrong ;;
        invalid) filter='.releaseNotes = "Not\tplain text"' ;;
      esac
      jq '{board:"vm", channel:"stable", version:"2"} + . | '"$filter" \
        ${noted.config.system.build.releaseNotes} > "feeds/$feed/metadata/index.json"
      (cd "feeds/$feed/metadata" && sha256sum index.json > SHA256SUMS)
      sign "$feed/metadata" "$key"
    done
    echo ' ' >> feeds/altered/metadata/index.json

    new_disk rotation
    start rotation original 'reject wrong-key refused; check_notes'
    completed original
    expect original "session started: release 1"

    start rotation offline 'notes releaseNotes; confirmed' -nic none
    completed offline
    start rotation overlap 'request check newer "available 4"; request stage replacement "staged 3"'
    completed overlap
    expect overlap "session started: release 2"

    start rotation replacement 'confirmed; request check replacement "current 3"; reject newer refused "gabe-station_2.efi gabe-station_3.efi"'
    completed replacement
    expect replacement "session started: release 3"
  '';
}
