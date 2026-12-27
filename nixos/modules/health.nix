# Confirms a new release, or returns to the previous one. docs/updates.md explains the trial.
#
# `systemd-boot` counts the starts of a new release. The checks here run only while it counts.
{
  config,
  lib,
  pkgs,
  ...
}:
let
  inherit (config.gabeStation) experiments health;
  inherit (config.system.boot.loader) ukiFile;

  probes = pkgs.linkFarm "gabe-station-probes" (
    lib.mapAttrs (
      name: text:
      lib.getExe (
        pkgs.writeShellApplication {
          inherit name text;
          runtimeInputs = [
            config.systemd.package
            pkgs.coreutils
            pkgs.gnugrep
            pkgs.util-linux
          ];
        }
      )
    ) health.probes
  );

  check = pkgs.writeShellApplication {
    name = "gabe-station-health";
    runtimeInputs = [ pkgs.coreutils ];
    runtimeEnv.PROBES = probes;
    text = lib.readFile ./health.sh;
  };

  confirm = pkgs.writeShellApplication {
    name = "gabe-station-confirm";
    runtimeInputs = [
      pkgs.coreutils
      pkgs.jq
      pkgs.util-linux
    ];
    text = lib.readFile ./boot-partition.sh + ''
      ${config.systemd.package}/lib/systemd/systemd-bless-boot --path="$runtime/esp" good
      echo "release ${config.system.image.version} is confirmed"
    '';
  };

  # The boot loader sets this variable when it counts the start.
  trial = "/sys/firmware/efi/efivars/LoaderBootCountPath-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f";
in
{
  options.gabeStation = {
    health.probes = lib.mkOption {
      type = lib.types.attrsOf lib.types.lines;
      description = "Shell scripts that must all succeed before a new release is confirmed. None can need the network.";
    };
    experiments = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      description = "Services that change hardware settings. They never start during a trial or from the safe boot entry.";
    };
  };

  config = {
    gabeStation.health.probes = lib.mapAttrs (_: lib.mkDefault) {
      store = ''
        grep --quiet --word-regexp "gabe.system=$(readlink /nix/store/current-system)" /proc/cmdline
      '';
      storage = ''
        findmnt /home > /dev/null
        touch /storage/system/health
        sync /storage/system/health
      '';
      # The factory settings are the only profile that a trial can use.
      profile = lib.concatMapStrings (name: ''
        ! systemctl is-active --quiet ${name}.service || exit 1
      '') experiments;
      graphics = ''
        ls -d /sys/class/drm/renderD*/device/driver > /dev/null
      '';
      # A host must say how it proves that its session is ready.
      session = "false";
    };

    systemd.services = {
      gabe-station-health = {
        description = "Check the health of this release";
        requiredBy = [ "boot-complete.target" ];
        before = [ "boot-complete.target" ];
        unitConfig.FailureAction = "reboot";
        serviceConfig = {
          Type = "oneshot";
          RemainAfterExit = true;
          ExecStart = lib.getExe check;
          TimeoutStartSec = "3min";
          StandardOutput = "journal+console";
        };
      };

      systemd-bless-boot = {
        unitConfig.RequiresMountsFor = "/storage";
        serviceConfig = {
          ExecStart = [
            ""
            (lib.getExe confirm)
          ];
          PrivateMounts = true;
          RuntimeDirectory = "gabe-station";
          RuntimeDirectoryPreserve = true;
          StandardOutput = "journal+console";
        };
      };
    }
    // lib.genAttrs experiments (_: {
      unitConfig = {
        ConditionPathExists = "!${trial}";
        ConditionKernelCommandLine = "!gabe.safe";
      };
    });

    # The kernel image also holds the safe entry, which differs only in its command line.
    system.build.uki = lib.mkForce (
      pkgs.runCommand ukiFile { nativeBuildInputs = [ pkgs.buildPackages.systemdUkify ]; } ''
        ukify=${pkgs.buildPackages.systemdUkify}/lib/systemd/ukify
        $ukify build --profile="ID=safe
        TITLE=Safe" --cmdline="${config.boot.uki.settings.UKI.Cmdline} gabe.safe" \
          --stub=${config.systemd.package}/lib/systemd/boot/efi/addon${pkgs.stdenv.hostPlatform.efiArch}.efi.stub --output=safe.efi
        mkdir $out
        $ukify build --config=${config.boot.uki.configFile} --join-profile=safe.efi --output="$out/${ukiFile}"
      ''
    );
  };
}
