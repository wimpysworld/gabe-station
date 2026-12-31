# AMD BC-250 board.
bc250-nixos:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  inherit (config.boot) kernelPackages;
  sensors = [
    (kernelPackages.callPackage "${bc250-nixos}/pkgs/nct6687d" { })
    (kernelPackages.callPackage "${bc250-nixos}/pkgs/bc250-vrm" { })
  ];
  tools = [
    pkgs.bc250-acpi-fix
    pkgs.bc250-memcfg
    pkgs.cyan-skillfish-governor-smu
  ];
in
{
  imports = [ ../../modules/appliance.nix ];

  gabeStation.update.board = "bc250";
  networking.hostName = "gabe-station";
  nixpkgs.hostPlatform = "x86_64-linux";
  nixpkgs.overlays = [ (import "${bc250-nixos}/pkgs") ];

  boot.kernelPackages = pkgs.linuxPackages_6_18;
  boot.kernelModules = [ "amdgpu" ];
  hardware.firmware = [ pkgs.linux-firmware ];

  # Keep the tools off PATH and the sensors out of the module tree. Probing
  # the NCT6687 can write registers even without a fan control service.
  system.extraDependencies = sensors ++ tools ++ [ pkgs.bc250-cec ];
  system.forbiddenDependenciesRegexes = [
    "-steamdeck-firmware"
    "-jupiter-dock-updater-bin"
  ];
  system.build.bc250Check = import ./checks.nix { inherit config pkgs sensors; };
  system.checks = [ config.system.build.bc250Check ];

  environment.etc."gabe-station/bc250.json".text = builtins.toJSON {
    nixpkgs = config.system.nixos.revision;
    bc250-nixos = bc250-nixos.rev;
    kernel = kernelPackages.kernel.version;
    linux-firmware = pkgs.linux-firmware.version;
    mesa = config.hardware.graphics.package.version;
    mesa32 = config.hardware.graphics.package32.version;
    # MastaG supplies only the CEC scripts, not kernel or Mesa patches.
    bc250-cec = pkgs.linux-cachyos-bc250-src.rev;
    packages = builtins.listToAttrs (
      map (package: lib.nameValuePair package.pname package.src.rev) (sensors ++ tools)
    );
  };
}
