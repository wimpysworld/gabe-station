# Disk image with two system slots.
#
# A release is one unified kernel image (UKI) and one SquashFS store. The UKI finds
# its store by partition label, and refuses to start a store that it was not built with.
{
  config,
  lib,
  modulesPath,
  pkgs,
  ...
}:
let
  inherit (config.system.image) version;
  inherit (config.system.boot.loader) ukiFile;
  inherit (pkgs.stdenv.hostPlatform) efiArch;

  toplevel = config.system.build.toplevel;
  systemName = baseNameOf toplevel;
  storeLabel = "store_${version}";

  slot = {
    Type = "linux-generic";
    SizeMinBytes = "12G";
    SizeMaxBytes = "12G";
  };
in
{
  imports = [ "${modulesPath}/image/repart.nix" ];

  # The image carries its own boot files, so NixOS installs no boot loader.
  boot.loader.grub.enable = false;

  # This unit writes to the EFI partition, which the running console does not mount.
  systemd.services.systemd-boot-random-seed.enable = false;

  boot.uki.settings.UKI.Cmdline = toString (
    [
      "init=/nix/store/current-system/init"
      "gabe.system=${systemName}"
    ]
    ++ config.boot.kernelParams
  );

  fileSystems."/nix/store" = {
    device = "/dev/disk/by-partlabel/${storeLabel}";
    fsType = "squashfs";
    options = [ "ro" ];
  };

  # initrd-cleanup starts the switch to the real system, even when initrd.target failed.
  # A unit that must be able to stop the boot is therefore a requirement of initrd-cleanup.
  boot.initrd.systemd.services.initrd-cleanup.requires = [ "initrd-fs.target" ];

  boot.initrd.systemd.services.check-store-identity = {
    description = "Check that the store belongs to this kernel";
    requiredBy = [ "initrd-cleanup.service" ];
    before = [ "initrd-cleanup.service" ];
    unitConfig = {
      DefaultDependencies = false;
      RequiresMountsFor = "/sysroot/nix/store";
    };
    serviceConfig = {
      Type = "oneshot";
      RemainAfterExit = true;
      StandardOutput = "journal+console";
      StandardError = "journal+console";
    };
    script = ''
      expected=
      for arg in $(< /proc/cmdline); do
        case "$arg" in
          gabe.system=*) expected="''${arg#gabe.system=}" ;;
        esac
      done
      actual="$(readlink /sysroot/nix/store/current-system)"
      if [ -z "$expected" ] || [ "$actual" != "$expected" ]; then
        echo "store mismatch: this kernel needs '$expected' but the slot holds '$actual'"
        exit 1
      fi
    '';
  };

  image.repart = {
    enable = true;
    # OVMF cannot boot the 4096 byte default.
    sectorSize = 512;
    compression.enable = true;
    partitions = {
      "10-esp" = {
        contents = config.system.build.bootFiles;
        repartConfig = {
          Type = "esp";
          Format = "vfat";
          SizeMinBytes = "1G";
          SizeMaxBytes = "1G";
        };
      };
      "20-slot-a".repartConfig = slot // {
        Label = storeLabel;
        CopyBlocks = "${config.system.build.storeImage}";
      };
      "30-slot-b".repartConfig = slot // {
        Label = "_empty";
      };
      "40-storage".repartConfig = {
        Type = (import ./partition-types.nix).storage;
        Format = "ext4";
        Label = "storage";
        SizeMinBytes = "512M";
      };
    };
  };

  system.image = {
    id = lib.mkDefault "gabe-station";
    version = lib.mkDefault "0.1.0";
  };

  system.build.bootFiles = {
    "/EFI/BOOT/BOOT${lib.toUpper efiArch}.EFI".source =
      "${config.systemd.package}/lib/systemd/boot/efi/systemd-boot${efiArch}.efi";
    "/EFI/Linux/${ukiFile}".source = "${config.system.build.uki}/${ukiFile}";
  };

  system.build.storeImage = pkgs.callPackage "${modulesPath}/../lib/make-squashfs.nix" {
    fileName = "store";
    storeContents = [ toplevel ];
    comp = "zstd";
    pseudoFiles = [ "current-system s 0777 0 0 ${systemName}" ];
  };
}
