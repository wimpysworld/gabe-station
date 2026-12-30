# QEMU virtual machine, for work without a board.
interactive:
{
  lib,
  modulesPath,
  pkgs,
  ...
}:
{
  imports = [
    "${modulesPath}/profiles/qemu-guest.nix"
    ../../modules/appliance.nix
    ./simulated-hardware.nix
    ./simulated-memory.nix
  ]
  ++ lib.optional (!interactive) ./simulated-session.nix;

  gabeStation.update.board = "vm";
  networking.hostName = "gabe-station-vm";
  nixpkgs.hostPlatform = "x86_64-linux";

  boot.kernelParams = lib.optional (!interactive) "console=ttyS0";
  gabeStation.health.probes.graphics = lib.mkIf (!interactive) "[ -e /dev/dri/card0 ]";

  jovian.steam.environment.ENABLE_GAMESCOPE_WSI = lib.mkIf interactive "0";
  environment.sessionVariables = lib.mkIf interactive {
    MESA_LOADER_DRIVER_OVERRIDE = "zink";
    GALLIUM_DRIVER = "zink";
  };
  # Show the updater until Steam takes over the base layer on the primary display.
  systemd.user.services.steam-launcher.serviceConfig.ExecStartPre = lib.mkIf interactive (
    lib.mkAfter [
      "-${lib.getExe pkgs.xprop} -root -f GAMESCOPECTRL_BASELAYER_APPID 32c -set GAMESCOPECTRL_BASELAYER_APPID 769"
    ]
  );
}
