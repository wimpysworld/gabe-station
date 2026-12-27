# AMD BC-250 board.
{
  imports = [ ../../modules/appliance.nix ];

  gabeStation.update.board = "bc250";
  networking.hostName = "gabe-station";
  nixpkgs.hostPlatform = "x86_64-linux";
}
