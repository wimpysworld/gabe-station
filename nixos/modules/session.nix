# Gaming Mode: the session of Jovian, started by `greetd`. docs/gaming-mode.md explains each override.
{
  config,
  jovian,
  lib,
  pkgs,
  ...
}:
let
  scriptPackages = [
    config.systemd.package
    pkgs.coreutils
  ];

  # Fails when a part of the session starts too often.
  attempt = pkgs.writeShellApplication {
    name = "gabe-station-attempt";
    runtimeInputs = scriptPackages;
    text = lib.readFile ./attempt.sh;
  };

  session = pkgs.writeShellApplication {
    name = "gabe-station-session";
    runtimeInputs = scriptPackages ++ [
      attempt
      config.networking.networkmanager.package
      pkgs.jovianPackages.gamescope
      pkgs.jovianPackages.gamescope-session
      pkgs.ncurses
    ];
    text = lib.readFile ./session.sh;
  };

  steamosUpdate = pkgs.writeShellApplication {
    name = "steamos-update";
    runtimeInputs = [ (pkgs.callPackage ../../pkgs/gabe-stationd { }) ];
    text = lib.readFile ./steamos-update.sh;
  };
in
{
  imports = map (name: "${jovian}/modules/${name}") [
    "jovian"
    "steam"
    "steamos"
  ];

  nixpkgs = {
    config.allowUnfreePredicate =
      package:
      lib.elem (lib.getName package) [
        "steam"
        "steam-jupiter-unwrapped"
        "steam-unwrapped"
        "steamdeck-hw-theme"
      ];
    overlays = lib.mkAfter [
      (_: prev: {
        jovianPackages = prev.jovianPackages.overrideScope (
          _: packages: {
            gamescope-session = packages.gamescope-session.overrideAttrs (old: {
              # Keep installed games when the disk is full, and use the size of the connected screen.
              postPatch = old.postPatch + ''
                substituteInPlace gamescope-session \
                  --replace-fail "minimum_free_disk_space_needed_megs=500" "minimum_free_disk_space_needed_megs=0" \
                  --replace-fail "-w 1280 -h 800 " ""
              '';
            });
            steamos-manager = packages.steamos-manager.overrideAttrs (old: {
              # Only these two actions pull in Steam Deck firmware and the dock updater.
              postPatch = old.postPatch + ''
                awk '/^\[/ { skip = /^\[update_(bios|dock)\]$/ } !skip' data/platform.toml > platform.toml
                mv platform.toml data/platform.toml
              '';
            });
            jovian-stubs = packages.jovian-stubs.overrideAttrs (old: {
              # The stub compares Nix profiles, which the console does not have.
              buildCommand = old.buildCommand + ''
                for update in holo-update steamos-polkit-helpers/steamos-update; do
                  ln --symbolic --force ${lib.getExe steamosUpdate} $out/bin/$update
                done
              '';
            });
          }
        );
      })
    ];
  };

  jovian = {
    steam.enable = true;
    steamos = {
      enableAutoMountUdevRules = false;
      enableDefaultCmdlineConfig = false;
      enableZram = false;
    };
  };
  security.wrappers.galileo-mura-extractor.enable = false;
  services.orca.enable = false;
  services.speechd.enable = false;

  environment.systemPackages = [ (import ../../nix/package.nix { inherit pkgs; }) ];

  # The same memory limits as Jovian, without its limits for swap. The console has no swap.
  services.earlyoom.extraArgs = [
    "-M"
    "409600,307200"
  ];

  networking.networkmanager.enable = true;
  security.rtkit.enable = true;
  services.pipewire = {
    enable = true;
    alsa.enable = true;
    alsa.support32Bit = true;
    pulse.enable = true;
  };

  services.greetd = {
    enable = true;
    settings.default_session = {
      user = "player";
      command = lib.getExe session;
    };
  };
  # greetd marks its session as a login screen on a text console.
  security.pam.services.greetd.rules.session.gaming-mode = {
    order = config.security.pam.services.greetd.rules.session.login.order - 10;
    control = "required";
    modulePath = "${config.security.pam.package}/lib/security/pam_env.so";
    settings = {
      conffile = pkgs.writeText "gaming-mode-environment" ''
        XDG_SESSION_TYPE OVERRIDE=wayland
        XDG_SESSION_CLASS OVERRIDE=user
        XDG_CURRENT_DESKTOP OVERRIDE=gamescope
      '';
      readenv = 0;
    };
  };

  # Steam handles the power button in Gaming Mode. The session script takes it over for that time.
  services.logind.settings.Login.HandlePowerKey = lib.mkForce "poweroff";

  systemd.user.services = {
    gamescope-session = {
      overrideStrategy = "asDropin";
      environment.PATH = lib.mkForce null;
    };
    steam-launcher = {
      overrideStrategy = "asDropin";
      environment.PATH = lib.mkForce null;
      serviceConfig.ExecStartPre = [
        "${lib.getExe attempt} client"
        "-${lib.getExe (pkgs.callPackage ../../pkgs/gabe-shortcut { })}"
      ];
    };
  };

  # Steam opens its interface in this process, after it has unpacked and updated itself.
  gabeStation.health.probes.session = ''
    ${lib.getExe' pkgs.procps "pgrep"} --uid player --older 10 --exact steamwebhelper > /dev/null
  '';
}
