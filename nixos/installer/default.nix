# Bootable USB media that installs one release, or repairs a console with it.
#
# `release` is the configuration of the host to install. The media carries the same store,
# kernel image and boot loader that the disk image of that host is made from.
{
  config,
  lib,
  pkgs,
  release,
  utils,
  ...
}:
let
  # An installed disk can hold a store of the same version, so the media needs its own label.
  storeLabel = "installer_${config.system.image.version}";

  storageType = (import ../modules/partition-types.nix).storage;

  payload = lib.mapAttrsToList (_: file: file.source) release.system.build.bootFiles ++ [
    release.system.build.storeImage
  ];

  # The disk layout of the release. A factory reset, which the repair uses, recreates the boot
  # files and both slots, and keeps the storage partition.
  layout =
    utils.systemdUtils.lib.definitions "repart.d"
      (pkgs.formats.ini {
        listsAsDuplicateKeys = true;
      })
      (
        lib.mapAttrs (_: partition: {
          Partition =
            partition.repartConfig
            // lib.optionalAttrs (partition.contents != { }) {
              CopyFiles = lib.mapAttrsToList (target: file: "${file.source}:${target}") partition.contents;
            }
            // lib.optionalAttrs (partition.repartConfig.Type != storageType) { FactoryReset = true; };
        }) release.image.repart.partitions
      );

  installer = pkgs.writeShellApplication {
    name = "gabe-station-installer";
    runtimeInputs = [
      config.systemd.package
      pkgs.coreutils
      pkgs.dosfstools
      pkgs.e2fsprogs
      pkgs.jq
      pkgs.util-linux
    ];
    runtimeEnv = {
      CHECKSUMS = pkgs.runCommand "SHA256SUMS" { } "sha256sum ${toString payload} > $out";
      LAYOUT = layout;
      # Show only the errors of systemd-repart.
      SYSTEMD_LOG_LEVEL = "err";
      STORAGE_TYPE = storageType;
      VERSION = release.system.image.version;
    };
    text = lib.readFile ./installer.sh;
  };
in
{
  imports = [ ../modules/base.nix ];

  networking.hostName = "gabe-station-installer";
  nixpkgs.hostPlatform = release.nixpkgs.hostPlatform;
  system.forbiddenDependenciesRegexes = release.system.forbiddenDependenciesRegexes;
  system.image = {
    id = "gabe-station-installer";
    inherit (release.system.image) version;
  };

  boot.kernelParams = lib.filter (lib.hasPrefix "console=") release.boot.kernelParams;
  boot.initrd.availableKernelModules = [
    "uas"
    "usb_storage"
  ];

  # An active volume group would keep the target disk busy.
  services.lvm.enable = false;

  fileSystems."/nix/store".device = lib.mkForce "/dev/disk/by-partlabel/${storeLabel}";
  image.repart.partitions = lib.mkForce {
    "10-esp" = {
      contents = config.system.build.bootFiles;
      repartConfig = {
        Type = "esp";
        Format = "vfat";
        SizeMinBytes = "256M";
        SizeMaxBytes = "256M";
      };
    };
    "20-store".repartConfig = {
      Type = "linux-generic";
      Label = storeLabel;
      CopyBlocks = "${config.system.build.storeImage}";
    };
  };

  # The installer owns the console, so no login prompt starts there.
  systemd.targets.getty.enable = false;
  systemd.services.installer = {
    description = "Gabe Station installer";
    wantedBy = [ "multi-user.target" ];
    serviceConfig = {
      Type = "idle";
      ExecStart = lib.getExe installer;
      Restart = "always";
      StandardInput = "tty";
      StandardOutput = "tty";
      StandardError = "tty";
      TTYPath = "/dev/console";
      TTYReset = true;
    };
  };
}
