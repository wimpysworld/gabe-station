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

  configuration = pkgs.writers.writeJSON "gabe-stationd.json" {
    release = config.system.image.version;
    updates = config.gabeStation.update.enable;
    profiles = descriptions hardware.profiles;
    tests = descriptions hardware.tests;
  };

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
    ++ map (name: "gabe-station-test-${name}") (lib.attrNames hardware.tests);

    environment.systemPackages = [ package ];
    services.dbus.packages = [ package ];
    security.polkit.enable = true;

    systemd.services = {
      gabe-stationd = {
        description = "Gabe Station operations";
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
        # The files hold only a name. The scripts are part of the image.
        script = ''
          requested=/run/gabe-station/profile
          selected=/storage/system/profiles/selected
          if [ -e "$requested" ]; then
            name="$(< "$requested")"
            rm "$requested"
            ${profiles}/"$name"
            # A profile that stops the console is not saved.
            echo "$name" > "$selected.tmp"
            sync "$selected.tmp"
            mv "$selected.tmp" "$selected"
            sync --file-system /storage
          else
            name="$(cat "$selected" || true)"
            case "$name" in
              ${lib.concatStringsSep " | " (lib.attrNames hardware.profiles)}) ;;
              *) name=safe ;;
            esac
            ${profiles}/"$name"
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
        inherit (test) script;
      };
    }) hardware.tests;
  };
}
