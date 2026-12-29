# Stands in for Steam, the compositor and the services that need a real board, so that the
# session runs without a graphics processor. The scripts and units around them are the real ones.
{ lib, pkgs, ... }:
{
  nixpkgs.overlays = lib.mkOrder 2000 [
    (final: prev: {
      jovianPackages = prev.jovianPackages.overrideScope (
        _: _:
        let
          # The first word of this file breaks one part.
          fault = "/home/player/simulated-fault";

          # Steam opens its interface in a process with this name.
          interface = final.writeShellScriptBin "steamwebhelper" ''
            while true; do sleep 1; done
          '';
          client = final.writeShellScriptBin "steam" ''
            read -r fault url < ${fault}
            case "$fault" in
              client) exit 1 ;;
              download)
                installed=~/.local/share/Steam/installed
                [ -e "$installed" ] || ${lib.getExe final.curl} --silent --fail --create-dirs --output "$installed" "$url" || exit 1
                ;;
            esac 2> /dev/null
            ${lib.getExe interface} &
            wait $!
          '';
          compositor = final.writeShellScriptBin "gamescope" ''
            ! grep -qs compositor ${fault} || exit 1
            # Standalone Gamescope waits for the application to exit, without starting Steam.
            if [ "$1" = -- ]; then
              [ -x "$2" ] || exit 1
              read -rsn 1
              exit
            fi
            while [ "$1" != -R ]; do shift; done
            echo ":1 gamescope-0" > "$2"
            while true; do sleep 1; done
          '';
          wrap = package: lib.makeOverridable (_: package.overrideAttrs { passthru.run = package; }) { };
        in
        {
          steam = wrap client;
          gamescope = wrap compositor;
          gamescope-wsi = final.emptyDirectory;
          kdePackages = {
            breeze = final.emptyDirectory;
            kconfig = final.writeShellScriptBin "kwriteconfig6" "true";
          };
          steam-unwrapped = final.runCommand "steam-unwrapped" { } ''
            mkdir -p $out/lib/steam
            tar --create --xz --file $out/lib/steam/bootstraplinux_ubuntu12_32.tar.xz --files-from /dev/null
          '';
        }
        // lib.genAttrs [
          "cecd"
          "dmemcg-booster"
          "holo-polkit-helpers"
          "ibus"
          "inputattach-cec-units"
          "jovian-updater-logo-helper"
          "mangohud"
          "powerbuttond"
          "scx-scheds"
          "steam_notif_daemon"
          "steamdeck-hw-theme"
          "steamos-manager"
          "vpower"
          "xdg-desktop-portal-gamescope"
          "xdg-desktop-portal-holo"
        ] (_: final.emptyDirectory)
      );
    })
  ];

  # The real client has these in the /usr/bin of its container.
  environment.etc.steamos-polkit-helpers.source = "${pkgs.jovianPackages.jovian-stubs}/bin/steamos-polkit-helpers";

  hardware.graphics.enable = lib.mkForce false;
  services.pipewire.alsa.support32Bit = lib.mkForce false;
  # Only a program can have privileges, not a script.
  security.wrappers.gamescope.enable = false;
  services.inputplumber.enable = lib.mkForce false;
}
