# QEMU virtual machine, for work without a board.
{ config, modulesPath, ... }:
{
  imports = [
    "${modulesPath}/profiles/qemu-guest.nix"
    ../../modules/appliance.nix
  ];

  boot.kernelParams = [ "console=ttyS0" ];
  gabeStation = {
    # QEMU has a display, but no graphics processor.
    health.probes = {
      graphics = "[ -e /dev/dri/card0 ]";
      session = "systemctl is-active --quiet simulated-session.service";
    };
    update.board = "vm";
  };
  networking.hostName = "gabe-station-vm";
  nixpkgs.hostPlatform = "x86_64-linux";

  # Stands in for Gaming Mode until the Steam session exists.
  systemd.services.simulated-session = {
    description = "Simulated gaming session";
    wantedBy = [ "multi-user.target" ];
    serviceConfig = {
      Type = "oneshot";
      RemainAfterExit = true;
      StandardOutput = "journal+console";
    };
    script = ''
      echo "simulated session started: release ${config.system.image.version}"
    '';
  };
}
