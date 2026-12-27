{
  description = "Gabe Station - NixOS-based immutable Steam console for the AMD BC-250";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";
  };

  outputs =
    {
      self,
      nixpkgs,
      ...
    }:
    let
      supportedSystems = [
        "x86_64-linux"
        "aarch64-darwin"
        "aarch64-linux"
      ];
      forAllSystems = nixpkgs.lib.genAttrs supportedSystems;

      linuxPkgs = import nixpkgs { system = "x86_64-linux"; };
      vmRunner =
        { config, ... }:
        linuxPkgs.callPackage ./pkgs/vm {
          image = "${config.system.build.image}/${config.image.filePath}";
        };
      # Bootable media that installs the release of another host.
      installerFor =
        host:
        nixpkgs.lib.nixosSystem {
          specialArgs.release = host.config;
          modules = [ ./nixos/installer ];
        };
    in
    {
      nixosConfigurations = {
        bc250 = nixpkgs.lib.nixosSystem { modules = [ ./nixos/hosts/bc250 ]; };
        bc250-installer = installerFor self.nixosConfigurations.bc250;
        vm = nixpkgs.lib.nixosSystem { modules = [ ./nixos/hosts/vm ]; };
        vm-installer = installerFor self.nixosConfigurations.vm;
      };

      apps.x86_64-linux.vm = {
        type = "app";
        program = nixpkgs.lib.getExe (vmRunner self.nixosConfigurations.vm);
        meta.description = "Boot the virtual machine host in QEMU";
      };

      checks.x86_64-linux =
        let
          testLib = import ./tests/lib.nix {
            pkgs = linuxPkgs;
            host = self.nixosConfigurations.vm;
            inherit installerFor vmRunner;
          };
        in
        {
          health = import ./tests/health.nix testLib;
          installer = import ./tests/installer.nix testLib;
          pairing = import ./tests/pairing.nix testLib;
          recovery = import ./tests/recovery.nix testLib;
          slots = import ./tests/slots.nix testLib;
          storage = import ./tests/storage.nix testLib;
          update = import ./tests/update.nix testLib;
        };

      packages = forAllSystems (
        system:
        let
          pkgs = import nixpkgs { inherit system; };
          package = import ./nix/package.nix { inherit pkgs self; };
        in
        # Expose the project package under its pname and as the default package,
        # only on systems that its meta.platforms allows.
        pkgs.lib.optionalAttrs
          (
            builtins.pathExists ./nix/package.nix && pkgs.lib.meta.availableOn pkgs.stdenv.hostPlatform package
          )
          {
            ${package.pname} = package;
            default = package;
          }
        // pkgs.lib.optionalAttrs (builtins.pathExists ./nix/lib/blender.nix) {
          blender-agent-bridge-extension = (import ./nix/lib/blender.nix { inherit pkgs; }).extension;
        }
      );
      devShells = forAllSystems (
        system:
        let
          pkgs = import nixpkgs { inherit system; };
        in
        {
          default = pkgs.mkShell {
            shellHook = import ./nix/hooks.nix { inherit pkgs; };
            packages =
              with pkgs;
              [
                actionlint
                gh
                just
              ]
              ++ import ./nix/loader.nix { inherit pkgs; };
          };
        }
        //
          pkgs.lib.optionalAttrs
            (system == "x86_64-linux" && builtins.pathExists ./nix/shells/go-ebitengine-android.nix)
            {
              android = import ./nix/shells/go-ebitengine-android.nix { inherit pkgs; };
            }
      );
    };
}
