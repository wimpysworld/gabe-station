# Writable data that both system slots share.
#
# The storage partition holds the player's home in /storage/home and root-only state in
# /storage/system. Everything else on the running console is discarded at power off.
{
  lib,
  pkgs,
  utils,
  ...
}:
let
  device = "/dev/disk/by-partlabel/storage";

  # Raise this only when an older release cannot read the new layout.
  format = "1";

  persistent = {
    "/home" = "/storage/home";
    "/etc/NetworkManager/system-connections" = "/storage/system/network";
    "/var/lib/alsa" = "/storage/system/sound";
    "/var/lib/bluetooth" = "/storage/system/bluetooth";
  };

  mountUnit = path: "${utils.escapeSystemdPath "/sysroot${path}"}.mount";
in
{
  fileSystems = {
    "/storage" = {
      inherit device;
      fsType = "ext4";
      autoResize = true;
      neededForBoot = true;
      # A console without storage must stop, not wait for the 90 second default.
      options = [ "x-systemd.device-timeout=30s" ];
    };
  }
  // lib.mapAttrs (_: source: {
    device = source;
    fsType = "none";
    options = [ "bind" ];
    neededForBoot = true;
  }) persistent;

  # Grow the partition to fill the disk. This changes nothing when it is already full.
  boot.initrd.systemd.repart = {
    enable = true;
    inherit device;
  };
  systemd.repart.partitions."10-storage".Type = (import ./partition-types.nix).storage;

  boot.initrd.systemd.services = {
    systemd-repart.before = [
      "systemd-fsck@${utils.escapeSystemdPath device}.service"
      (mountUnit "/storage")
    ];

    prepare-storage = {
      description = "Check and prepare the storage partition";
      requiredBy = [ "initrd-cleanup.service" ];
      before = [ "initrd-cleanup.service" ] ++ map mountUnit (lib.attrNames persistent);
      unitConfig = {
        DefaultDependencies = false;
        RequiresMountsFor = "/sysroot/storage";
      };
      serviceConfig = {
        Type = "oneshot";
        RemainAfterExit = true;
        StandardOutput = "journal+console";
        StandardError = "journal+console";
      };
      script = ''
        set -euo pipefail
        system=/sysroot/storage/system

        # Write through a temporary file, so that a power cut cannot leave an empty one.
        save() {
          cat > "$1.tmp"
          sync "$1.tmp"
          mv "$1.tmp" "$1"
        }

        if [ -e "$system/format" ]; then
          found="$(< "$system/format")"
          if [ "$found" != ${format} ]; then
            echo "storage refused: it has format '$found' but this release needs '${format}'"
            exit 1
          fi
        fi

        install -d -m 0755 /sysroot/storage/home
        install -d -m 0700 "$system" "$system"/{bluetooth,network,profiles,sound,swap,updates}
        [ -e "$system/format" ] || echo ${format} | save "$system/format"

        [ -s "$system/machine-id" ] || tr -d - < /proc/sys/kernel/random/uuid | save "$system/machine-id"
        install -D -m 0444 "$system/machine-id" /sysroot/etc/machine-id

        # Steam shows an error in place of the clock when there is no time zone.
        [ -L "$system/localtime" ] || ln -s /etc/zoneinfo/UTC "$system/localtime"
        cp -P --remove-destination "$system/localtime" /sysroot/etc/localtime
      '';
    };
  };

  # Steam sets the time zone through this service, which stops 30 seconds after its last request.
  # The time zone is a link, which a bind mount cannot replace.
  systemd.services.systemd-timedated = {
    unitConfig.RequiresMountsFor = "/storage";
    serviceConfig.ExecStopPost = "+${pkgs.writeShellScript "save-time-zone" ''
      saved=/storage/system/localtime
      ${pkgs.coreutils}/bin/cp -P --remove-destination /etc/localtime "$saved.tmp"
      ${pkgs.coreutils}/bin/mv --no-target-directory "$saved.tmp" "$saved"
      ${pkgs.coreutils}/bin/sync --file-system /storage
    ''}";
  };

  # The fixed user ID keeps the ownership of saved files the same in every release.
  users.users.player = {
    isNormalUser = true;
    uid = 1000;
  };
}
