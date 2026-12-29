# Gaming Mode returns after one failure, and repeated failures end at the maintenance screen.
{ pkgs, run, ... }:
let
  probe = ''
    fault() { echo "$*" > /home/player/simulated-fault; }
    setup=/home/player/.local/share/Steam/installed
    maintenance() { grep -q "could not start Steam" /dev/vcs1; }
    wait_for() { until "$@"; do sleep 0.5; done; }
    restart_client() { pkill steamwebhelper; }

    # The first download fails until the player tries again.
    first_use() {
      fault download http://10.0.2.2:8000/client
      restart_client
      wait_for maintenance
      [ ! -e "$setup" ] || fail "the download worked too early"
      curl --silent http://10.0.2.2:8000/use/ready
      echo "maintenance: the first download failed"
      wait_for ready
      ! maintenance || fail "the maintenance screen is still open"
    }
    # Without a network, a client that repeats its setup never gets ready.
    offline() { wait_for ready; }

    # A client that stops once, for example to change the account, comes back by itself.
    sign_out() {
      systemd-inhibit --list | grep -q "handle-power-key.*block" || fail "Steam does not own the power button"
      compositor="$(pgrep --exact gamescope)"
      old="$(pgrep --exact steamwebhelper)"
      account=/home/player/.local/share/Steam/userdata/123/config
      runuser -u player -- mkdir -p "$account"
      restart_client
      while [ "$(pgrep --exact steamwebhelper)" = "$old" ] || ! ready; do sleep 0.5; done
      grep -aqF /run/current-system/sw/bin/gabe-control "$account/shortcuts.vdf" || fail "the shortcut is missing"
      [ "$(pgrep --exact gamescope)" = "$compositor" ] || fail "the whole session started again"
      ! maintenance || fail "one exit opened the maintenance screen"
    }

    compositor_crash() {
      fault compositor
      pkill --exact gamescope
      wait_for maintenance
      echo "maintenance: the compositor stopped"
      sleep infinity
    }

    # Release 2 is on trial. The checks would confirm a ready session within 40 seconds.
    trial_crash() {
      wait_for maintenance
      echo "maintenance: the client stopped"
      wait_for pgrep --uid player --full --exact '.*/gamescope -- /run/current-system/sw/bin/gabe-control'
      sleep 45
      ! ready || fail "recovery started Steam"
      ! maintenance || fail "the Control Centre closed early"
      echo "maintenance: the Control Centre is open"
      wait_for maintenance
      [ "$(systemctl is-active gabe-station-health || true)" = activating ] || fail "the checks ended"
      echo "maintenance: release 2 is not confirmed"
    }
  '';
in
run {
  name = "session";
  inherit probe;
  packages = [
    pkgs.python3
    pkgs.socat
  ];
  script = ''
    # monitor <directory> <console text> <QEMU command>: acts for the player after that text.
    monitor() {
      until grep -qs "$2" "$1/serial.log"; do sleep 0.5; done
      echo "$3" | socat - "UNIX-CONNECT:$1/monitor" > /dev/null
    }
    # play <directory> <log name> <step> <console text> <QEMU command>
    play() {
      : > "$1/serial.log"
      monitor "$1" "$4" "$5" &
      start "$1" "$2" "$3" -monitor "unix:$1/monitor,server,nowait"
    }

    first_use() {
      new_disk first
      mkdir -p feeds/ready
      echo client > feeds/ready/client
      python3 -I ${./feed.py} 8000 2> /dev/null &
      feed=$!
      play first first-use first_use "the first download failed" "sendkey ret"
      completed first-use
      kill "$feed"

      start first offline offline -nic none
      completed offline
    }

    faults() {
      new_disk faults
      start faults sign-out sign_out
      completed sign-out
      play faults compositor compositor_crash "the compositor stopped" system_powerdown
      expect compositor "maintenance: the compositor stopped"
      expect compositor "reboot: Power down"
    }

    trial_crash() {
      new_disk trial
      start trial before-trial "fault client"
      completed before-trial
      install_two trial
      mren -i "$(esp trial)" ::/EFI/Linux/gabe-station_2.efi gabe-station_2+3-0.efi
      monitor trial "the Control Centre is open" "sendkey esc" &
      play trial trial-crash trial_crash "the client stopped" "sendkey c"
      completed trial-crash
      refuse trial-crash "is confirmed"
      expect trial-crash "maintenance: release 2 is not confirmed"
    }

    first_use & one=$!
    faults & two=$!
    trial_crash & three=$!
    wait $one
    wait $two
    wait $three
  '';
}
