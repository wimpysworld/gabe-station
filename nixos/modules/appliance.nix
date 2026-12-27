# Settings that every Gabe Station host shares.
{
  imports = [
    ./base.nix
    # The only paths that survive a reboot.
    ./storage.nix
    ./update.nix
  ];
}
