# QEMU virtual machine, for work without a board.
{ modulesPath, ... }:
{
  imports = [
    "${modulesPath}/profiles/qemu-guest.nix"
    ../../modules/appliance.nix
  ];

  networking.hostName = "gabe-station-vm";
  nixpkgs.hostPlatform = "x86_64-linux";
}
