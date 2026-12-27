# A new release gets three attempts. Only a session that stays ready confirms it.
{ release, run, ... }:
let
  probe = ''
    published() {
      mkdir -p /run/check
      mount -o ro /dev/disk/by-partlabel/esp /run/check
      (cd /run/check/EFI/Linux && echo *.efi)
      umount /run/check
    }
    # entries <expected files>
    entries() { [ "$(published)" = "$1" ] || fail "the boot entries are $(published)"; }
    # experiment <expected state>
    experiment() {
      state="$(systemctl is-active experiment || true)"
      [ "$state" = "$1" ] || fail "the experiment is $state"
    }

    # The session of release 2 stops after its probe has passed.
    late_fault() {
      if grep -q "IMAGE_VERSION=.*2" /etc/os-release; then
        experiment inactive
        sleep 5
        systemctl stop simulated-session
        sleep infinity
      fi
      entries "gabe-station_1.efi gabe-station_2+0-3.efi"
    }
    success() {
      experiment inactive
      while [ "$(systemctl is-active systemd-bless-boot || true)" != active ]; do sleep 1; done
      entries "gabe-station_1.efi gabe-station_2.efi"
      experiment inactive
    }
  '';
  build =
    version: module:
    (release version probe).extendModules {
      modules = [
        module
        {
          gabeStation.experiments = [ "experiment" ];
          systemd.services.experiment = {
            wantedBy = [ "multi-user.target" ];
            before = [ "probe.service" ];
            serviceConfig = {
              Type = "oneshot";
              RemainAfterExit = true;
            };
            script = "true";
          };
        }
      ];
    };
  one = build "1" { };
  two = build "2" {
    boot.initrd.systemd.services.hang = {
      requiredBy = [ "initrd-root-fs.target" ];
      before = [ "sysroot.mount" ];
      unitConfig = {
        ConditionKernelCommandLine = "hang";
        DefaultDependencies = false;
      };
      serviceConfig = {
        Type = "oneshot";
        TimeoutStartSec = "infinity";
        StandardOutput = "journal+console";
      };
      script = ''
        echo "cut the power"
        sleep infinity
      '';
    };
  };
in
run {
  name = "health";
  inherit one two;
  script = ''
    new_trial() {
      new_disk "$1"
      install_two "$1"
      mren -i "$(esp "$1")" ::/EFI/Linux/gabe-station_2.efi gabe-station_2+3-0.efi
    }

    late_fault() {
      new_trial late
      start late late-fault late_fault
      completed late-fault
      [ "$(grep -c "session started: release 2" late-fault.log)" = 3 ] || abort late-fault "did not make three attempts"
      expect late-fault "the session probe passed, and then failed"
      expect late-fault "simulated session started: release 1"
      refuse late-fault "is confirmed"
    }

    early_hang() {
      new_trial early
      for attempt in 1 2 3; do
        start early "hang-$attempt" true -smbios type=11,value=io.systemd.stub.kernel-cmdline-extra=hang
        expect "hang-$attempt" "cut the power"
      done
      start early after-hangs 'entries "gabe-station_1.efi gabe-station_2+0-3.efi"'
      completed after-hangs
      expect after-hangs "simulated session started: release 1"
    }

    success() {
      new_trial good
      start good confirmed success -nic none
      completed confirmed
      expect confirmed "release 2 is confirmed"

      start good next "experiment active"
      completed next
      expect next "simulated session started: release 2"

      echo "default *@safe" > good/loader.conf
      mcopy -i "$(esp good)" good/loader.conf ::/loader/loader.conf
      start good safe "experiment inactive"
      completed safe
      expect safe "simulated session started: release 2"
    }

    late_fault & one=$!
    early_hang & two=$!
    success & three=$!
    wait $one
    wait $two
    wait $three
  '';
}
