# Runs gabe-stationd, which offers the updates and the hardware operations to its clients.
{
  config,
  lib,
  pkgs,
  ...
}:
let
  inherit (config.gabeStation) hardware;

  package = pkgs.callPackage ../../pkgs/gabe-stationd { };
  simulated = config.gabeStation.update.board == "vm";

  operations =
    kind:
    lib.mkOption {
      type = lib.types.attrsOf (
        lib.types.submodule {
          options = {
            description = lib.mkOption {
              type = lib.types.str;
              description = "Text that the player sees.";
            };
            script = lib.mkOption {
              type = lib.types.lines;
              description = "Shell script that root runs.";
            };
          };
        }
      );
      default = { };
      description = "Hardware ${kind} by name. A client can only choose one of these names.";
    };

  descriptions = lib.mapAttrs (_: operation: operation.description);

  settings = pkgs.writers.writeJSON "gabe-stationd.json" (
    {
      inherit simulated;
      release = config.system.image.version;
      updates = config.gabeStation.update.enable;
      profiles = descriptions hardware.profiles;
      tests = descriptions hardware.tests;
    }
    // lib.optionalAttrs simulated {
      driver = "vm-${config.system.image.version}";
      test = "load-3";
    }
  );
  configuration =
    if config.gabeStation.update.notes == null then
      settings
    else
      pkgs.runCommand "gabe-stationd.json" { } ''
        ${lib.getExe pkgs.jq} -s add ${settings} ${config.system.build.releaseNotes} > "$out"
      '';

  # Lists the boot entries, because the updater has not run since the start of the console.
  list = pkgs.writeShellApplication {
    name = "gabe-station-releases";
    runtimeInputs = [
      pkgs.coreutils
      pkgs.jq
      pkgs.util-linux
    ];
    text = lib.readFile ./boot-partition.sh + "save_releases";
  };

  profiles = pkgs.linkFarm "gabe-station-profiles" (
    lib.mapAttrs (
      name: profile:
      lib.getExe (
        pkgs.writeShellApplication {
          inherit name;
          text = profile.script;
        }
      )
    ) hardware.profiles
  );

  checkCooling = "${package}/bin/gabe-stationd --check-cooling";
  journal = "${package}/bin/gabe-stationd ${configuration} --journal";
  updateGuard = lib.mkIf (simulated && config.gabeStation.update.enable) {
    after = [ "gabe-station-driver.service" ];
    environment.QUALIFICATION_FREE = pkgs.writeShellScript "qualification-free" "exec ${journal} free";
  };
  resetMemory = "systemctl start gabe-station-memory-reset.service";
  lock = flags: ''
    exec {lock}> /run/simulated-hardware.lock
    ${pkgs.util-linux}/bin/flock ${flags} "$lock"
  '';
in
{
  options.gabeStation.hardware = {
    profiles = operations "profiles";
    tests = operations "tests";
  };

  config = {
    # The factory settings. A board with other profiles must undo their changes here.
    gabeStation.hardware.profiles.safe = {
      description = lib.mkDefault "Factory settings";
      script = lib.mkDefault "true";
    };
    gabeStation.experiments = [
      "gabe-station-profile"
    ]
    ++ lib.optionals simulated [
      "gabe-station-cooling"
      "gabe-station-qualification"
    ]
    ++ map (name: "gabe-station-test-${name}") (lib.attrNames hardware.tests);

    environment.systemPackages = [ package ];
    services.dbus.packages = [ package ];
    security.polkit.enable = true;

    systemd.services = {
      "gabe-station-update@" = updateGuard;
      gabe-station-rollback = updateGuard;
      gabe-stationd = {
        description = "Gabe Station operations";
        after = lib.optional simulated "gabe-station-driver.service";
        path = [
          config.systemd.package
          pkgs.coreutils
        ];
        unitConfig.RequiresMountsFor = "/storage";
        serviceConfig = {
          Type = "dbus";
          BusName = "world.wimpys.GabeStation1";
          ExecStartPre = lib.getExe list;
          ExecStart = "${package}/bin/gabe-stationd ${configuration}";
          Restart = "on-failure";
          PrivateMounts = true;
          RuntimeDirectory = "gabe-station";
          RuntimeDirectoryPreserve = true;
        };
      };

      gabe-station-cooling = lib.mkIf simulated {
        description = "Stop simulated experiments when cooling fails";
        wantedBy = [ "multi-user.target" ];
        before = [ "gabe-station-profile.service" ];
        unitConfig = {
          RequiresMountsFor = "/storage";
          StartLimitIntervalSec = 0;
        };
        serviceConfig = {
          Restart = "always";
          RestartSec = 1;
        };
        script = ''
          while true; do
            if [ -e /run/simulated-experiment ] && ! ${checkCooling}; then
              # Fail running tests, then wait for their writers and any profile save.
              systemctl kill --signal=KILL 'gabe-station-test-*.service' gabe-station-qualification.service || true
              (
                ${lock ""}
                ${profiles}/safe
                ${journal} reset
                rm -f /run/simulated-qualification
                # Keep the lock until swapoff succeeds, even if the sensor recovers.
                until ${resetMemory}; do sleep 1; done
                rm -f /run/simulated-experiment
              )
            fi
            sleep 1
          done
        '';
      };

      gabe-station-profile = {
        description = "Apply the hardware profile";
        wantedBy = [ "multi-user.target" ];
        unitConfig = {
          RequiresMountsFor = "/storage";
          StartLimitIntervalSec = 0;
        };
        serviceConfig = {
          Type = "oneshot";
          RemainAfterExit = true;
        };
        script =
          if simulated then
            ''
              requested=/run/gabe-station/profile
              if [ -e "$requested" ]; then
                name="$(< "$requested")"
                rm "$requested"
                # Never wait for a monitor that is retrying swapoff.
                ${lock "-n"}
                ${journal} free
                case "$name" in
                  safe | balanced) ${journal} "$name" ;;
                  *) exit 1 ;;
                esac
              else
                ${lock ""}
                name="$(${journal} boot)"
              fi
              if [ "$name" = balanced ]; then
                touch /run/simulated-experiment
                if ${profiles}/balanced && ${journal} applied; then
                  case "$(${journal} phase)" in
                    running) echo running > /run/simulated-qualification && exit 0 ;;
                    selected | passed) exit 0 ;;
                  esac
                fi
                ${profiles}/safe
                ${journal} fail
                rm -f /run/simulated-qualification
                exit 1
              else
                ${profiles}/safe
                ${resetMemory}
              fi
            ''
          else
            ''
              requested=/run/gabe-station/profile
              selected=/storage/system/profiles/selected
              save=false
              if [ -e "$requested" ]; then
                name="$(< "$requested")"
                rm "$requested"
                save=true
              else
                name="$(cat "$selected" || true)"
                case "$name" in
                  ${lib.concatStringsSep " | " (lib.attrNames hardware.profiles)}) ;;
                  *) name=safe ;;
                esac
              fi
              ${profiles}/"$name"
              # A profile that stops the console is not saved.
              if "$save"; then
                echo "$name" > "$selected.tmp"
                sync "$selected.tmp"
                mv "$selected.tmp" "$selected"
                sync --file-system /storage
              fi
            '';
      };

      gabe-station-driver = lib.mkIf simulated {
        description = "Capture the profile seen by the simulated driver at boot";
        wantedBy = [ "multi-user.target" ];
        after = [ "gabe-station-profile.service" ];
        unitConfig.RequiresMountsFor = "/storage";
        serviceConfig.Type = "oneshot";
        script = ''
          ${lock ""}
          if [ -e /run/simulated-hardware ]; then
            cp /run/simulated-hardware /run/simulated-driver
          else
            # Safe and counted boots skip every experiment, including profile application.
            ${journal} safe-boot
            echo safe > /run/simulated-driver
          fi
        '';
      };

      gabe-station-qualification = lib.mkIf simulated {
        description = "Qualify the simulated profile under load";
        wantedBy = [ "multi-user.target" ];
        after = [ "gabe-station-driver.service" ];
        unitConfig.RequiresMountsFor = "/storage";
        script = ''
          ${lock ""}
          # The marker is empty until a planned reboot consumes the permission.
          [ -s /run/simulated-qualification ] || exit 0
          [ "$(${journal} phase)" = running ]
          [ "$(< /run/simulated-driver)" = balanced ]
          ${checkCooling}
          ${journal} cores
          ${hardware.tests.load.script}
          ${journal} passed
          rm -f /run/simulated-load-active
          rm -f /run/simulated-qualification
        '';
        postStop = ''
          if [ "$SERVICE_RESULT" != success ] || [ "$EXIT_CODE" != exited ]; then
            rm -f /run/simulated-load-active
            ${lock ""}
            # The cooling monitor may already have reset the profile.
            if [ "$(< /run/simulated-hardware)" = balanced ]; then
              ${profiles}/safe
              ${journal} load-failed
              rm -f /run/simulated-qualification
            fi
          fi
        '';
      };
    }
    // lib.mapAttrs' (name: test: {
      name = "gabe-station-test-${name}";
      value = {
        description = "Hardware test: ${test.description}";
        unitConfig.StartLimitIntervalSec = 0;
        serviceConfig.Type = "oneshot";
        script =
          lib.optionalString simulated ''
            ${lock "-n"}
            ${journal} free
            touch /run/simulated-experiment
            ${checkCooling}
          ''
          + test.script;
      };
    }) hardware.tests;
  };
}
