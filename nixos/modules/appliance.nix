# Settings that every Gabe Station host shares.
{
  # Nix builds the image. The running console has no Nix daemon or tools.
  nix.enable = false;

  # The root is disposable. State that must survive a reboot gets its own mount.
  fileSystems."/" = {
    device = "tmpfs";
    fsType = "tmpfs";
    options = [ "mode=0755" ];
  };

  # The disk image owns the boot files, so NixOS installs no boot loader.
  boot.loader.grub.enable = false;

  system.stateVersion = "26.11";
}
