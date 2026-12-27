# Settings that every Gabe Station host shares.
{
  imports = [ ./image.nix ];

  # Nix builds the image. The running console has no Nix daemon or tools.
  nix.enable = false;

  # The root is disposable. State that must survive a reboot gets its own mount.
  fileSystems."/" = {
    device = "tmpfs";
    fsType = "tmpfs";
    options = [ "mode=0755" ];
  };

  system.stateVersion = "26.11";
}
