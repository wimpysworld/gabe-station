# Replays the update requests of the Steam client. docs/gaming-mode.md has the expected results.
{
  keys,
  pkgs,
  run,
  two,
  ...
}:
let
  probe = ''
    systemctl start network-online.target

    # steam <expected exit code> <argument>...: sends a request from the session at the console.
    steam() {
      expected="$1"
      shift
      code=0
      runuser -u player -- env XDG_RUNTIME_DIR=/run/user/1000 systemd-run --user --pipe --wait --quiet \
        /etc/steamos-polkit-helpers/steamos-update "$@" > /run/answer 2>&1 || code=$?
      echo "request: '$*' gave $code with $(gabectl status --json | jq --raw-output .update)"
      [ "$code" = "$expected" ] || fail "'$*' gave $code instead of $expected"
    }
    # says <expected answer>
    says() { [ "$(cat /run/answer)" = "$1" ] || fail "the answer is '$(cat /run/answer)' instead of '$1'"; }
    # state <expected result of the updater>
    state() {
      state="$(gabectl status --json | jq --raw-output .update)"
      [ "$state" = "$1" ] || fail "the state is '$state' instead of '$1'"
    }
    use() { curl --silent "http://10.0.2.2:8000/use/$1"; }

    replay() {
      steam 0 --supports-duplicate-detection
      says ""
      [ ! -e /run/gabe-station/job.json ] || fail "the question about the feature started a job"

      steam 7 --enable-duplicate-detection check
      says ""
      state offline
      steam 1
      says ""
      state offline

      use unsigned
      steam 7 check
      state refused

      use good
      steam 0 check
      says "available 2"
      steam 0 --enable-duplicate-detection check
      says "available 2"

      # The download stops at half.
      curl --silent http://10.0.2.2:8000/stall/store/50
      steam 1 --enable-duplicate-detection &
      until curl --silent --fail http://10.0.2.2:8000/stalled; do sleep 0.2; done
      until [ "$(gabectl status --json | jq .job.progress)" -gt 10 ]; do sleep 0.2; done
      systemctl kill gabe-station-update@stage
      wait $!
      state "failed 2"
      grep --quiet '^[0-9]*%$' /run/answer || fail "no progress before the failure: $(cat /run/answer)"

      use good
      steam 0 --enable-duplicate-detection
      state "staged 2"
      grep --quiet '^[0-9]*%$' /run/answer || fail "no progress was reported"
      ! grep --invert-match '^[0-9]*%$' /run/answer || fail "the answer has other text"

      steam 0
      says ""
      steam 8 check
      says "staged 2"
      # The player restarts the console. The update never does.
      sleep 10
    }
  '';
  name = "gabe-station-vm-stable";
in
run {
  name = "steam-update";
  inherit probe;
  packages = [
    pkgs.gnupg
    pkgs.python3
  ];
  script = ''
    cp -r ${keys} keys
    chmod -R u=rwX,go= keys
    mkdir -p feeds/{good,unsigned}
    ln -s ${two.config.system.build.release}/* feeds/good/
    (cd feeds/good && sha256sum ${name}* > SHA256SUMS)
    cp -P feeds/good/* feeds/unsigned/
    GNUPGHOME=$PWD/keys/good gpg --batch --detach-sign --output feeds/good/SHA256SUMS.gpg feeds/good/SHA256SUMS
    python3 ${./feed.py} 8000 2> server.log &

    new_disk vm
    start vm replay replay
    completed replay
    [ "$(grep -c "session started" replay.log)" = 1 ] || abort replay "restarted the console"
    # The first download stopped halfway. The repeated request downloaded nothing.
    [ "$(grep -c "sent /good/.*store" server.log)" = 2 ] || abort replay "downloaded a staged release again"
  '';
}
