{ pkgs, ... }:
let
  station = pkgs.callPackage ../pkgs/gabe-stationd { };
  # Ebitengine loads these libraries at run time.
  libraryPath = pkgs.lib.makeLibraryPath (
    with pkgs;
    [
      libGL
      libX11
      libXcursor
      libXext
      libXi
      libXinerama
      libXrandr
      libXrender
    ]
  );
in
pkgs.buildGoModule {
  pname = "gabe-control";
  inherit (station) version src vendorHash;
  subPackages = [
    "cmd/gabe-control"
    "internal/control"
  ];
  env.CGO_ENABLED = 0;
  ldflags = [ "-r ${libraryPath}" ];
  dontPatchELF = true;
  passthru = { inherit libraryPath; };
  meta = {
    inherit (station.meta) license;
    platforms = pkgs.lib.platforms.linux;
    mainProgram = "gabe-control";
  };
}
