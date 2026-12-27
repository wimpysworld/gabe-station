# Settings that every bootable image shares: the console and the installer.
{
  imports = [ ./image.nix ];

  # Nix builds the image. The running system has no Nix daemon or tools.
  nix.enable = false;

  # The root is disposable. Every change to it is lost at power off.
  fileSystems."/" = {
    device = "tmpfs";
    fsType = "tmpfs";
    options = [ "mode=0755" ];
  };

  system.stateVersion = "26.11";
}
