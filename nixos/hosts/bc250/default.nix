# AMD BC-250 board.
{
  imports = [ ../../modules/appliance.nix ];

  networking.hostName = "gabe-station";
  nixpkgs.hostPlatform = "x86_64-linux";
}
