# Two clients share the operations of gabe-stationd. Only the player at the console can use them.
{
  keys,
  pkgs,
  run,
  two,
  ...
}:
let
  probe = ''
    status() { gabectl status --json | jq --raw-output "$1"; }
    # is <query> <expected value>
    is() { [ "$(status "$1")" = "$2" ] || fail "$1 is $(status "$1") instead of $2"; }
    # player <argument>...: runs gabectl in the session at the console
    player() {
      runuser -u player -- env XDG_RUNTIME_DIR=/run/user/1000 \
        systemd-run --user --pipe --wait --quiet /run/current-system/sw/bin/gabectl "$@" 2>&1
    }
    # refused <expected text> <command>...
    refused() {
      expected="$1"
      shift
      if answer="$("$@" 2>&1)"; then fail "$* succeeded"; fi
      grep --quiet "$expected" <<< "$answer" || fail "$* answered: $answer"
    }
    # answers <expected last line> <command>...
    answers() {
      expected="$1"
      shift
      answer="$("$@")" || fail "$* failed: $answer"
      [ "$(tail --lines 1 <<< "$answer")" = "$expected" ] || fail "$* answered: $answer"
    }

    # The player is also the user of this shell, but it has no session at the console.
    unauthorised() {
      for request in check stage rollback "restart 1" "profile balanced" "test load" diagnostics; do
        refused "not authorised" runuser -u player -- gabectl $request
      done
      is .job null
      [ ! -e /run/gabe-station/state ] || fail "an unauthorised request changed the state"
      [ "$(cat /run/simulated-hardware)" = safe ] || fail "an unauthorised request changed the hardware"
    }

    clients() {
      systemctl start network-online.target
      gabectl stage > /dev/null &
      client=$!
      until [ "$(status .job.state)" = running ]; do sleep 0.1; done
      job="$(status .job.id)"
      kill $client
      systemctl restart gabe-stationd
      is .job.state running
      is .job.id "$job"
      refused "another operation" player test load
      refused "another operation" gabectl restart 1
      answers "staged 2" player stage
      is .job.id "$job"
      answers "staged 2" gabectl stage
      is .next 2
      is .previous 1
      refused "release \"2\" starts next" player restart 1
    }

    trial() {
      is .release 2
      refused "on trial" player profile balanced
      refused "on trial" player test load
      is .profile safe
      until [ "$(status .trial)" = false ]; do sleep 1; done
      is .next 2
    }

    hardware() {
      answers balanced player profile balanced
      is .profile balanced
      [ "$(cat /run/simulated-hardware)" = balanced ] || fail "the profile was not applied"
      refused "no such operation" player profile ../balanced
      answers passed player test load
      touch /run/simulated-instability
      refused failed player test load

      report="$(player diagnostics)"
      grep --quiet '"release": "1"' <<< "$report" || fail "the report has no status"
      ! grep --quiet "$(cat /etc/machine-id)" <<< "$report" || fail "the report has the machine ID"
    }

    # The console restarts twice, and runs this again each time.
    story() {
      release="$(status .release)"
      echo "phase: release $release"
      if [ "$release" = 2 ]; then
        trial
        answers "rejected 2" player rollback
        is .next 1
        refused "no previous release" player rollback
        touch /home/player/returned
        sync
        player restart 1
        sleep infinity
      elif [ ! -e /home/player/returned ]; then
        unauthorised
        clients
        sync
        player restart 2
        sleep infinity
      fi
      answers "rejected 2" player check
      hardware
    }

    offline() {
      is .release 1
      is .next 1
      is .profile balanced
      [ "$(cat /run/simulated-hardware)" = balanced ] || fail "the saved profile was not applied"
      refused offline player check
      is .update offline
    }
  '';
  name = "gabe-station-vm-stable";
in
run {
  name = "service";
  inherit probe;
  packages = [
    pkgs.gnupg
    pkgs.python3
  ];
  script = ''
    cp -r ${keys} keys
    chmod -R u=rwX,go= keys
    mkdir -p feeds/good
    ln -s ${two.config.system.build.release}/* feeds/good/
    (cd feeds/good && sha256sum ${name}* > SHA256SUMS)
    GNUPGHOME=$PWD/keys/good gpg --batch --detach-sign --output feeds/good/SHA256SUMS.gpg feeds/good/SHA256SUMS
    python3 ${./feed.py} 8000 2> server.log &
    until ${pkgs.curl}/bin/curl --silent http://127.0.0.1:8000/use/good; do sleep 0.1; done

    new_disk vm
    start vm story story
    completed story
    [ "$(grep -o "phase: release ." story.log | tr '\n' ' ')" = "phase: release 1 phase: release 2 phase: release 1 " ] || abort story "did not restart into 2 and back into 1"
    [ "$(grep -c "sent /good/.*store" server.log)" = 1 ] || abort story "downloaded the release more than once"

    start vm offline offline -nic none
    completed offline
  '';
}
