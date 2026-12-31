# Stages signed releases in the inactive slot. docs/updates.md explains the order of the writes.
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.gabeStation.update;
  inherit (config.system.image) id version;

  # The signature covers the file names, so a release for another board or channel never matches.
  feedName = "${id}-${cfg.board}-${cfg.channel}";
  # Two lines fit below the update actions at 720p.
  line = "[!-~]([ -~]{0,62}[!-~])?";
  notesPattern = "\\A${line}(\n${line})?\\z";

  transfer = source: target: {
    Transfer.ProtectVersion = "%A";
    Source = {
      Type = "url-file";
      Path = cfg.url;
      MatchPattern = source;
    };
    Target = {
      InstancesMax = 2;
    }
    // target;
  };

  # The updater writes and publishes in the order of the names.
  transfers = {
    "10-store" = transfer "${feedName}_@v.store" {
      Type = "partition";
      Path = "/run/gabe-station/disk";
      MatchPattern = "store_@v";
      MatchPartitionType = "linux-generic";
    };
    "20-kernel" = transfer "${feedName}_@v.efi" {
      Type = "regular-file";
      Path = "/run/gabe-station/esp/EFI/Linux";
      # A new release gets three attempts. `systemd-boot` does not count a read-only file.
      MatchPattern = "${id}_@v+@l-@d.efi ${id}_@v+@l.efi ${id}_@v.efi";
      Mode = "0644";
      TriesLeft = 3;
      TriesDone = 0;
    };
  };

  definitions =
    directory: names:
    lib.mapAttrs' (name: value: {
      name = "gabe-station/update/${directory}/${name}.transfer";
      value.text = lib.generators.toINI { } value;
    }) (lib.getAttrs names transfers);

  updater = pkgs.writeShellApplication {
    name = "gabe-station-update";
    runtimeInputs = [
      pkgs.coreutils
      pkgs.curl
      pkgs.gnugrep
      pkgs.gnupgMinimal
      pkgs.gnused
      pkgs.jq
      pkgs.util-linux
    ];
    runtimeEnv = {
      FEED = cfg.url;
      BOARD = cfg.board;
      CHANNEL = cfg.channel;
      NOTES_PATTERN = notesPattern;
      IMAGE = id;
      RUNNING = version;
      SYSUPDATE = "${config.systemd.package}/lib/systemd/systemd-sysupdate";
      # Without this setting, the updater also trusts the keys of other distributions.
      SYSTEMD_OPENPGP_KEYRING = cfg.keyring;
    };
    text = lib.readFile ./boot-partition.sh + lib.readFile ./update.sh;
  };

  service = operation: {
    unitConfig = {
      RequiresMountsFor = "/storage";
      # A player can repeat a request at any time.
      StartLimitIntervalSec = 0;
    };
    serviceConfig = {
      Type = "oneshot";
      ExecStart = "${lib.getExe updater} ${operation}";
      # systemd-sysupdate reports its progress here. `systemctl status` shows it.
      NotifyAccess = "all";
      # The boot partition is mounted for this service only.
      PrivateMounts = true;
      PrivateTmp = true;
      RuntimeDirectory = "gabe-station";
      RuntimeDirectoryPreserve = true;
    };
  };
in
{
  options.gabeStation.update = {
    enable = lib.mkEnableOption "signed updates";
    board = lib.mkOption {
      type = lib.types.strMatching "[a-z0-9]+";
      description = "Board that this image is for.";
    };
    channel = lib.mkOption {
      type = lib.types.strMatching "[a-z]+";
      default = "stable";
      description = "Release channel that this console follows.";
    };
    url = lib.mkOption {
      type = lib.types.str;
      description = "Directory with the release files, `SHA256SUMS` and `SHA256SUMS.gpg`.";
    };
    keyring = lib.mkOption {
      type = lib.types.path;
      description = "OpenPGP public keys that can sign a release.";
    };
    notes = lib.mkOption {
      type = lib.types.nullOr lib.types.path;
      default = null;
      description = "Plain text release notes for the running image.";
    };
  };

  config = lib.mkMerge [
    {
      # The files that a feed publishes for this release.
      system.build.release = pkgs.linkFarm "${feedName}_${version}" {
        "${feedName}_${version}.store" = config.system.build.storeImage;
        "${feedName}_${version}.efi" = "${config.system.build.uki}/${config.system.boot.loader.ukiFile}";
      };
    }
    (lib.mkIf (cfg.notes != null) {
      system.build.releaseNotes = pkgs.runCommand "notes.json" { } ''
        head -c 131 ${cfg.notes} | ${lib.getExe pkgs.jq} -Rs --arg pattern ${lib.escapeShellArg notesPattern} '
          rtrimstr("\n") | if test($pattern) then {releaseNotes: .} else {} end
        ' > "$out"
      '';
    })
    (lib.mkIf cfg.enable {
      environment.etc =
        definitions "all" (lib.attrNames transfers) // definitions "kernel" [ "20-kernel" ];

      # `check` looks for a release. `stage` also installs it, and never restarts the console.
      systemd.services."gabe-station-update@" = {
        description = "Gabe Station update (%i)";
        wants = [ "network-online.target" ];
        after = [ "network-online.target" ];
      }
      // service "%i";

      # The previous release is on the disk, so this needs no network.
      systemd.services.gabe-station-rollback = {
        description = "Return to the previous Gabe Station release";
      }
      // service "rollback";
    })
  ];
}
