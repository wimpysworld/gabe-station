{ pkgs, ... }:
let
  control = import ./package.nix { inherit pkgs; };
in
pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
  (pkgs.writeTextFile {
    name = "gabe-control-libraries";
    destination = "/nix-support/setup-hook";
    text = ''
      export LD_LIBRARY_PATH="${control.libraryPath}''${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
    '';
  })
]
