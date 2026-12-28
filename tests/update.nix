# Requests updates from good and bad feeds. Only a signed, newer release for this board is staged.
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
    # reject <feed> <expected state>
    reject() {
      request stage "$1" "$2"
      [ "$(published)" = gabe-station_1.efi ] || fail "$1 published $(published)"
    }

    rejects_then_stages() {
      reject missing offline
      reject unsigned refused
      reject wrong-key refused
      reject other-board "current 1"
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
  one = release "1" probe;
  two = release "2" probe;
  name = "gabe-station-vm-stable";
in
run {
  name = "update";
  inherit one two;
  packages = [
    pkgs.gnupg
    pkgs.python3
  ];
  script = ''
    cp -r ${keys} keys
    chmod -R u=rwX,go= keys
    # sign <feed> <key>
    sign() { GNUPGHOME=$PWD/keys/$2 gpg --batch --detach-sign --output "feeds/$1/SHA256SUMS.gpg" "feeds/$1/SHA256SUMS"; }
    sums() { (cd "feeds/$1" && sha256sum ${name}* > SHA256SUMS); }

    mkdir -p feeds/{good,unsigned,wrong-key,other-board,older,newer,damaged}
    ln -s ${two.config.system.build.release}/* feeds/good/
    sums good
    cp -P feeds/good/* feeds/unsigned/
    cp -P feeds/good/* feeds/wrong-key/
    sign good good
    sign wrong-key wrong

    # A signed list for another board, which a mirror serves to this one.
    for part in store efi; do
      ln -s ../good/${name}_2.$part feeds/other-board/gabe-station-bc250-stable_2.$part
    done
    (cd feeds/other-board && sha256sum *.* > SHA256SUMS)
    sign other-board good

    for part in store efi; do
      echo old > feeds/older/${name}_0.9.$part
      echo new > feeds/newer/${name}_3.$part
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

    # A request for /use/<name> selects the feed that every later request reads.
    cat > server.py <<'PYTHON'
    import http.server, os, sys
    class Handler(http.server.SimpleHTTPRequestHandler):
        feed = "missing"
        def do_GET(self):
            if self.path.startswith("/use/"):
                Handler.feed = os.path.basename(self.path)
                self.send_response(204)
                self.end_headers()
            else:
                self.path = f"/{Handler.feed}{self.path}"
                print("sent", self.path, file=sys.stderr, flush=True)
                super().do_GET()
    os.chdir("feeds")
    http.server.ThreadingHTTPServer(("127.0.0.1", 8000), Handler).serve_forever()
    PYTHON
    python3 server.py 2> server.log &

    new_disk vm
    start vm staged rejects_then_stages
    completed staged
    [ "$(grep -c "sent /good/.*store" server.log)" = 1 ] || abort staged "downloaded a staged release again"
    cmp --bytes "$(stat --format %s ${one.config.system.build.storeImage})" --ignore-initial "$(offset vm 1):0" \
      vm/disk.raw ${one.config.system.build.storeImage} || abort staged "changed the running slot"

    # Release 2 is on trial, so it must not replace release 1.
    start vm updated 'request stage older "current 2"; request stage newer "unconfirmed 2"'
    completed updated
    expect updated "simulated session started: release 2"

    # Release 2 has no attempts left. The console must not download it again.
    mren -i "$(esp vm)" "::/EFI/Linux/gabe-station_2+2-1.efi" "gabe-station_2+0-3.efi"
    start vm rejected 'request stage good "rejected 2"'
    completed rejected
    expect rejected "simulated session started: release 1"

    # The free slot is smaller than the store.
    new_disk small
    echo "size=200M" | sfdisk --quiet --no-reread -N 3 small/disk.raw
    start small too-small 'reject good "failed 2"'
    completed too-small
  '';
}
