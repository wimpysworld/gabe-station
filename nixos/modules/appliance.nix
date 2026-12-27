# Settings that every Gabe Station host shares.
{
  imports = [
    ./image.nix
    ./storage.nix
  ];

  # Nix builds the image. The running console has no Nix daemon or tools.
  nix.enable = false;

  # The root is disposable. Only the paths in storage.nix survive a reboot.
  fileSystems."/" = {
    device = "tmpfs";
    fsType = "tmpfs";
    options = [ "mode=0755" ];
  };

  system.stateVersion = "26.11";
}
