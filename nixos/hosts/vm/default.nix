# QEMU virtual machine, for work without a board.
{ modulesPath, ... }:
{
  imports = [
    "${modulesPath}/profiles/qemu-guest.nix"
    ../../modules/appliance.nix
    ./simulated-hardware.nix
    ./simulated-memory.nix
    ./simulated-session.nix
  ];

  boot.kernelParams = [ "console=ttyS0" ];
  gabeStation = {
    # QEMU has a display, but no graphics processor.
    health.probes.graphics = "[ -e /dev/dri/card0 ]";
    update.board = "vm";
  };
  networking.hostName = "gabe-station-vm";
  nixpkgs.hostPlatform = "x86_64-linux";
}
