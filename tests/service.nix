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
    sensors=/run/simulated-sensors.json
    journal=/storage/system/profiles/selected
    swap=/storage/system/swap/memory
    zswap=/sys/module/zswap/parameters/enabled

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
    wait_for() {
      local deadline=$((SECONDS + 15))
      until "$@"; do
        if (( SECONDS >= deadline )); then fail "timed out: $*"; return 1; fi
        sleep 0.1
      done
    }

    fan() {
      jq --argjson rpm "$1" '.fanRPM = $rpm' "$sensors" > "$sensors.tmp"
      mv "$sensors.tmp" "$sensors"
    }
    factory() {
      wait_for grep -qx safe /run/simulated-hardware
      wait_for jq -e '.phase == "failed" and .candidate == "safe"' "$journal"
    }
    driver() {
      wait_for grep -qx "$1" /run/simulated-driver
      is .profile "$1"
    }
    cpu() {
      is .cpu.active "$1"
      is .cpu.qualified "$2"
      is .cpu.powerOffRequired "$3"
    }
    graphics() {
      status '{profile, cpu, qualification, graphics} | @json'
      is .graphics.active "$1"
      is .graphics.qualified "$2"
      is .graphics.recommended "$3"
      is .graphics.maximum 40
      is '.graphics.safe.mask | @json' '[7,7,7,7]'
      is .graphics.excluded '[]'
    }
    memory_off() {
      [ ! -e /run/simulated-memory ] && ! grep -q "^$swap[[:space:]]" /proc/swaps && grep -qx N "$zswap"
    }

    game_storage() {
      local total before after reading
      read -r total before < <(df -B1 --output=size,avail /home/player | tail -n 1)
      reading="$(status .storage)"
      after="$(df -B1 --output=avail /home/player | tail -n 1)"
      # The player can write to storage between readings.
      jq -e --argjson total "$total" --argjson a "$before" --argjson b "$after" '
        .totalBytes == $total and .availableBytes >= ([$a, $b] | min) and .availableBytes <= ([$a, $b] | max)
      ' <<< "$reading" || fail "game storage disagrees with df: $reading"
    }

    # The player is also the user of this shell, but it has no session at the console.
    unauthorised() {
      for request in check stage rollback "restart 1" "profile balanced" "test load" "qualify --confirm" diagnostics; do
        refused "not authorised" runuser -u player -- gabectl $request
      done
      refused hang player qualify
      grep -q Safe <<< "$answer" || fail "the warning omitted Safe recovery"
      grep -q "power off" <<< "$answer" || fail "the warning omitted power-off recovery"
      is .qualification.phase idle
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
      refused "another operation" player qualify --confirm
      answers "staged 2" player stage
      is .job.id "$job"
      answers "staged 2" gabectl stage
      is .next 2
      is .previous 1
      refused "release change pending" player qualify --confirm
      refused "release \"2\" starts next" player restart 1
    }

    trial() {
      is .release 2
      refused "on trial" player profile balanced
      refused "on trial" player profile safe
      refused "on trial" player test load
      refused "on trial" player test memory-4
      refused "on trial" player qualify --confirm
      driver safe
      cpu 6 false false
      until [ "$(status .trial)" = false ]; do sleep 1; done
      is .next 2
    }

    hardware() {
      refused failed player test memory-4
      [ ! -e "$swap" ] && memory_off || fail "the comparison changed a small disk"
      answers balanced player profile balanced
      is .profile balanced
      is .qualification.phase selected
      is .qualification.lastPass safe
      [ "$(cat /run/simulated-hardware)" = balanced ] || fail "the profile was not applied"
      refused "no such operation" player profile ../balanced
      answers passed player test load
      cpu 6 false false
      graphics 24 24 24
      is .qualification.phase selected
      touch /run/simulated-instability
      refused failed player test load
      is .failedUnits "$(systemctl --failed --plain --no-legend | wc -l)"
      is '.failedUnits > 0' true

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

    compare_memory() {
      (set -C; echo unrelated > "$swap")
      refused failed player test memory-4
      cmp "$swap" <<< unrelated && rm "$swap" || fail "the comparison changed an unrelated file"

      for split in "512-dynamic 512" "4 4096" "6 6144" "8 8192"; do
        set -- $split
        answers passed player test "memory-$1"
        is .cooling.memoryMiB "$2"
        grep -qx "$2" /run/simulated-memory || fail "wrong memory split"
        grep -q "^$swap[[:space:]]" /proc/swaps && grep -qx Y "$zswap" || fail "swap or zswap is off"
      done
      [ "$(stat -c '%a %s' "$swap")" = "600 17179869184" ] || fail "wrong swap mode or size"
    }

    offline() {
      # Lose cooling after the saved profile takes effect, before any client connects.
      wait_for grep -qx balanced /run/simulated-driver
      [ ! -e "$swap" ] && memory_off || fail "the console allocated swap at boot"
      fan 0
      factory
      is .simulated true
      game_storage
      cpu 6 false false
      is .release 1
      is .next 1
      is .profile safe
      is .cooling.reason "fan stopped"
      refused "fan stopped" player profile balanced
      refused offline player check
      is .update offline

      wait_for test ! -e /run/simulated-experiment
      refused "fan stopped" player qualify --confirm
      fan 1800
      answers balanced player profile balanced
      is .cooling.reason ""
      compare_memory
      grep -qx balanced /run/simulated-hardware || fail "the profile was not restored"

      touch /run/simulated-load-hold
      gabectl test load > /dev/null &
      client=$!
      wait_for test -e /run/simulated-load-active
      kill "$client"
      wait "$client" || true
      [ -e /run/simulated-load-active ] || fail "the load stopped with its client"

      # Keep the monitor retrying the reset while the player requests another job.
      reset=gabe-station-memory-reset.service
      dropin=/run/systemd/system/$reset.d
      mkdir -p "$dropin"
      printf '%s\n' '[Service]' 'ExecStartPre=/run/current-system/sw/bin/false' > "$dropin/fail.conf"
      systemctl daemon-reload
      fan null
      factory
      wait_for test ! -e /run/simulated-load-active
      wait_for jq -e '.argument == "load" and .state == "failed"' /run/gabe-station/job.json
      is .job.state failed
      is .cooling.reason "fan speed missing"
      is .cooling.fanRPM null
      wait_for systemctl is-failed --quiet "$reset"
      is .cooling.memoryMiB 8192
      refused safe timeout 15 gabectl profile safe
      is .job.state failed
      refused offline timeout 15 gabectl check
      fan 1800
      refused balanced timeout 15 gabectl profile balanced
      is .profile safe

      rm "$dropin/fail.conf"
      systemctl daemon-reload
      wait_for memory_off
      [ -e "$swap" ] || fail "the reset removed the swap file"
      is .cooling.memoryMiB 0
    }

    # The probe runs again after the requested restart. Never request a second attempt.
    qualify() {
      if [ ! -e /home/player/qualifying ]; then
        driver safe
        cpu 6 false false
        is .qualification.phase failed
        touch /home/player/qualifying
        player qualify --confirm
        sleep infinity
      fi
      driver balanced
      is .qualification.attempts 1
    }

    passed() {
      wait_for jq -e '.phase == "passed"' "$journal"
      is .qualification.lastPass balanced
      cpu 8 true false
      graphics 38 40 38
      is '.graphics.balanced.mask | @json' '[31,31,31,15]'
      is '.graphics.performance.mask | @json' '[31,31,31,31]'
      is '.graphics | .balanced.frameUs < .performance.frameUs and .balanced.frameUs < .safe.frameUs' true
    }

    # Both trials use one restart each. The last restart is the player's, not a retry.
    combined() {
      if [ "$1" = graphics ]; then
        local fault=.graphics.trial.graphics reason="combined graphics failed"
      else
        local fault=.combinedAnswer reason="CPU and memory failed"
      fi
      if [ -e /home/player/restarted ]; then
        driver safe
        cpu 8 false true
        graphics 24 24 24
        is .qualification.phase failed
        is .qualification.reason "$reason"
        is .qualification.attempts 1
        [ ! -e /run/simulated-load-active ] || fail "the load restarted"
        refused "power off" player qualify --confirm
        rm /home/player/{qualifying,unlocked,restarted}
        return
      fi

      qualify
      wait_for test -e /run/simulated-load-active
      cpu 8 false false
      graphics 38 24 24
      is .qualification.phase running
      launch=/storage/system/profiles/eight-core-launch
      if [ ! -e /home/player/unlocked ]; then
        rm /run/simulated-load-hold
        passed
        stat -c '%i %y' "$launch" > /home/player/unlocked
        player qualify --confirm
        sleep infinity
      fi

      # Eight cores still need a correct result, but must not be unlocked again.
      stat -c '%i %y' "$launch" | cmp - /home/player/unlocked || fail "unlocked twice"
      jq "$fault = 0" "$sensors" > "$sensors.tmp"
      mv "$sensors.tmp" "$sensors"
      rm /run/simulated-load-hold
      factory
      is .profile safe
      cpu 8 false true
      graphics 24 24 24
      is .qualification.reason "$reason"
      refused "power off" player qualify --confirm
      answers safe player profile safe
      cpu 8 false true
      touch /home/player/restarted
      player restart 1
      sleep infinity
    }

    cold() {
      driver safe
      cpu 6 false false
      graphics 24 24 24
      is .qualification.phase failed
      [ ! -e /run/simulated-load-active ] || fail "the load restarted"
    }

    interrupt() {
      wait_for test -e /run/simulated-load-active
      is .qualification.phase running
      is .qualification.lastPass safe
      refused "another operation" player qualify --confirm
      # Hold the load through loss of the firmware reading and a daemon restart.
      systemctl stop gabe-station-cooling
      mv "$sensors" "$sensors.saved"
      systemctl restart gabe-stationd
      is .cooling.reason "sensors missing"
      refused "another operation" player stage
      is .job null
      if systemctl start gabe-station-update@stage; then fail "direct stage succeeded"; fi
      [ ! -e /run/gabe-station/state ] || fail "stage started the updater"
      mv "$sensors.saved" "$sensors"
      systemctl start gabe-station-cooling
      is .qualification.phase running
      echo client > /home/player/simulated-fault
      sync /home/player/simulated-fault
      [ -e /run/simulated-load-active ] || fail "the load stopped before the cut"
      echo "cut the power"
      sleep infinity
    }

    recovered() {
      cold
      is .qualification.attempts 1
      is .qualification.reason interrupted
    }

    safe_entry() {
      cold
      is .qualification.attempts 0
      refused "safe mode" player qualify --confirm
      refused "safe mode" player profile safe
      refused "safe mode" player test memory-4
      memory_off || fail "the safe entry activated the comparison"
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

    truncate --size 64G vm/disk.raw
    start vm offline offline -nic none
    completed offline

    # Qualification must leave both the confirmed entry and the rejected release alone.
    entries() {
      trace vm "$1"
      expect "$1" "entry: gabe-station_1.efi"
      expect "$1" "entry: gabe-station_2+0-0.efi"
    }
    start vm running 'qualify; interrupt' -fw_cfg name=opt/hold,string=yes
    expect running "cut the power"
    refuse running "probe failed"
    entries running
    start vm recovered 'recovered; ! ready || fail "Steam started"; rm /home/player/simulated-fault'
    completed recovered
    entries recovered
    start vm repeated 'recovered; rm /home/player/qualifying'
    completed repeated
    entries repeated

    for fault in cores graphics; do
      start vm "$fault" "combined $fault" -fw_cfg name=opt/hold,string=yes
      completed "$fault"
      [ "$(grep -c "session started" "$fault.log")" = 4 ] || abort "$fault" "unexpected restart count"
      entries "$fault"
    done

    # Stop QEMU before the planned restart and choose Safe with the intent still pending.
    start vm pending '
      cold
      is .qualification.reason "combined graphics failed"
      is .qualification.attempts 1
      player qualify --confirm
      sleep infinity
    ' -no-reboot
    refuse pending "probe failed"
    entries pending
    echo "default *@safe" > vm/loader.conf
    mcopy -o -i "$(esp vm)" vm/loader.conf ::/loader/loader.conf
    start vm safe safe_entry
    completed safe

    # A fresh launch must not honour the restart permission from the previous one.
    new_disk journal
    start journal abandoned 'player qualify --confirm; sleep infinity' -no-reboot
    refuse abandoned "probe failed"
    start journal passed 'qualify; passed'
    completed passed
    mv journal/board-uuid journal/old-board-uuid
    start journal moved 'driver safe; answers balanced player profile balanced; echo broken > "$journal"'
    completed moved
    start journal corrupt 'driver safe; answers balanced player profile balanced'
    completed corrupt
    install_two journal
    boot journal 2 incompatible 'is .release 2; is .trial false; driver safe'
    completed incompatible
  '';
}
