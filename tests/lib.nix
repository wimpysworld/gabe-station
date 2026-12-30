# Builds test releases, and runs shell tests against their disks in QEMU.
{
  pkgs,
  host,
  installerFor,
  vmRunner,
}:
let
  # Each build makes its own test keys. Only the public part goes into an image.
  keys =
    pkgs.runCommand "gabe-station-test-keys"
      {
        nativeBuildInputs = [ pkgs.gnupg ];
        outputs = [
          "out"
          "public"
        ];
      }
      ''
        for name in good wrong; do
          mkdir -m 0700 -p $out/$name
          GNUPGHOME=$out/$name gpg --batch --passphrase "" --quick-generate-key "$name test key" ed25519 sign never
        done
        GNUPGHOME=$out/good gpg --export > $public
        rm -f $out/*/S.*
      '';

  # A release that runs the script of `start` after the session, and then powers off. All tests
  # share these releases, so what only one test needs must have no effect on the others.
  release =
    version:
    host.extendModules {
      modules = [
        {
          system.image.version = version;

          gabeStation.update = {
            enable = true;
            url = "http://10.0.2.2:8000";
            keyring = keys.public;
          };

          # initrd-parse-etc can ask for the switch to the real system just after a check has
          # failed, which cancels the emergency shell. Always ask, so that a check which does
          # not hold is found every time.
          boot.initrd.systemd.services.late-switch = {
            wantedBy = [ "emergency.target" ];
            after = [ "emergency.target" ];
            unitConfig.DefaultDependencies = false;
            serviceConfig = {
              Type = "oneshot";
              RemainAfterExit = true;
              ExecStart = "/bin/systemctl start --no-block initrd-cleanup.service";
            };
          };

          # Stops the boot before the health checks can run.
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

          # Only the service check holds the load across the planned restart.
          systemd.services.gabe-station-profile.preStart = ''
            if [ -e /sys/firmware/qemu_fw_cfg/by_name/opt/hold/raw ]; then
              touch /run/simulated-load-hold
            fi
          '';

          systemd.services.probe = {
            wantedBy = [ "multi-user.target" ];
            after = [ "greetd.service" ];
            path = [
              "/run/current-system/sw"
              pkgs.jq
            ];
            serviceConfig.StandardOutput = "journal+console";
            script = ''
              set -E
              fail() { echo "probe failed: $1"; }
              trap 'fail "it stopped in: $BASH_COMMAND"; systemctl poweroff' ERR

              # Every start checks the saves that the first start of the disk wrote. A console that
              # restarts by itself runs the same step again.
              saves() {
                if [ "$1" = new ] && [ ! -e /home/player/saves.sums ]; then
                  runuser -u player -- sh -c 'mkdir ~/saves && cd ~/saves && head -c 8M /dev/urandom | split -b 1M && sha256sum * > ../saves.sums'
                  sync
                  echo "saves written"
                else
                  (cd /home/player/saves && sha256sum --quiet --check ../saves.sums) || fail "the saves changed"
                fi
              }
              ready() { pgrep --uid player --exact steamwebhelper > /dev/null; }
              # A step breaks the simulated session on purpose with this file.
              until ready || [ -e /home/player/simulated-fault ]; do sleep 0.5; done
              ! ready || echo "session started: release ${version}"

              modprobe qemu_fw_cfg
              step="$(cat /sys/firmware/qemu_fw_cfg/by_name/opt/step/raw)"
              eval "$step"
              echo "probe finished: $(readlink -f /run/current-system)"
              systemctl poweroff
            '';
          };
        }
      ];
    };

  releases = map release [
    "1"
    "2"
    "3"
  ];
  one = builtins.elemAt releases 0;
  two = builtins.elemAt releases 1;
in
{
  inherit
    installerFor
    keys
    one
    pkgs
    releases
    two
    ;

  # Runs a script with release 1 in slot A and release 2 for slot B. Each start runs `probe` in
  # the virtual machine before the script of `start`.
  run =
    {
      name,
      probe,
      packages ? [ ],
      script,
    }:
    pkgs.runCommand "gabe-station-${name}"
      {
        nativeBuildInputs = [
          (vmRunner one)
          pkgs.e2fsprogs
          pkgs.jq
          pkgs.mtools
          pkgs.qemu_kvm
          pkgs.util-linux
          pkgs.zstd
        ]
        ++ packages;
        requiredSystemFeatures = [ "kvm" ];
      }
      ''
        # Each function takes the state directory of a virtual machine first.
        offset() { echo $(( $(sfdisk --json "$1/disk.raw" | jq ".partitiontable.partitions[$2].start") * 512 )); }
        esp() { echo "$1/disk.raw@@$(offset "$1" 0)"; }
        write_slot() { dd if="$3" of="$1/disk.raw" bs=1M oflag=seek_bytes seek="$(offset "$1" "$2")" conv=notrunc status=none; }

        new_disk() {
          mkdir "$1"
          zstd --decompress --sparse --quiet ${one.config.system.build.image}/${one.config.image.filePath} -o "$1/disk.raw"
          chmod 0644 "$1/disk.raw"
          mmd -i "$(esp "$1")" ::/loader
        }
        install_two() {
          write_slot "$1" 2 ${two.config.system.build.storeImage}
          sfdisk --quiet --part-label "$1/disk.raw" 3 store_2
          mcopy -i "$(esp "$1")" ${two.config.system.build.uki}/*.efi ::/EFI/Linux/
        }

        # boot <directory> <release> <log name> [<script to run after the probe>]
        boot() {
          echo "default gabe-station_$2.efi" > "$1/loader.conf"
          mcopy -o -i "$(esp "$1")" "$1/loader.conf" ::/loader/loader.conf
          start "$1" "$3" "''${4-}"
        }
        # start <directory> <log name> [<script to run after the probe> [<QEMU option>...]]
        start() {
          : > "$1/serial.log"
          {
            cat ${pkgs.writeText "probe" probe}
            [ -e "$1/saves" ] && echo "saves old" || echo "saves new"
            echo "''${3-}"
          } > "$1/step"
          timeout 600 gabe-station-vm "$1" -fw_cfg "name=opt/step,file=$1/step" "''${@:4}" < /dev/null > /dev/null &
          vm=$!
          # A refused boot never powers off, so stop at the emergency shell.
          while kill -0 "$vm" 2>/dev/null && ! grep -qE "emergency mode|cut the power" "$1/serial.log"; do sleep 0.5; done
          # Leave time for a boot that wrongly continues to start the session.
          grep -q "cut the power" "$1/serial.log" || { sleep 10 & wait -n "$vm" $! || true; }
          kill "$vm" 2>/dev/null || true
          wait "$vm" || true
          tr -d '\r' < "$1/serial.log" > "$2.log"
          ! grep -q "saves written" "$2.log" || touch "$1/saves"
          refuse "$2" "the saves changed"
        }

        # trace <directory> <log name>: adds the slots and boot entries after a boot to its log.
        trace() {
          {
            sfdisk --json "$1/disk.raw" | jq -r '.partitiontable.partitions[1,2] | "slot: \(.name) \(.type)"'
            mdir -b -a -i "$(esp "$1")" ::/EFI/Linux | sed 's|.*/|entry: |' | sort
          } | tee -a "$2.log"
        }

        # A failed check keeps nothing but its build log, so that log holds the evidence.
        failureHook() {
          for disk in */disk.raw; do
            echo "== $disk"
            trace "''${disk%/*}" slots
          done
          for log in *.log; do
            echo "== $log"
            cat "$log"
          done
          cat failures
        }

        abort() { echo "FAIL: $1 $2" | tee -a failures; exit 1; }
        expect() { grep -qF "$2" "$1.log" || abort "$1" "has no '$2'"; }
        refuse() { ! grep -qF "$2" "$1.log" || abort "$1" "has '$2'"; }
        completed() { expect "$1" "probe finished"; refuse "$1" "probe failed"; }

        ${script}

        mkdir $out
        cp *.log $out/
      '';
}
