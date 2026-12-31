{
  description = "Gabe Station - NixOS-based immutable Steam console for the AMD BC-250";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";
    bc250-nixos = {
      url = "github:e-tho/bc250-nixos/d5d2bdb8d43e53a30c1545ad50ecfbdc221fd09e";
      flake = false;
    };
    # Only its packages and three of its modules. docs/gaming-mode.md explains which.
    jovian = {
      url = "github:Jovian-Experiments/Jovian-NixOS/b4aac7aebdba55550b1d4b04ccb524b9ed325313";
      flake = false;
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      bc250-nixos,
      jovian,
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
        interactive:
        { config, ... }:
        linuxPkgs.callPackage ./pkgs/vm {
          inherit interactive;
          image = "${config.system.build.image}/${config.image.filePath}";
        };
      host =
        module:
        nixpkgs.lib.nixosSystem {
          specialArgs = { inherit jovian; };
          modules = [ module ];
        };
      # Bootable media that installs the release of a console.
      installerFor =
        console:
        nixpkgs.lib.nixosSystem {
          specialArgs.release = console.config;
          modules = [ ./nixos/installer ];
        };
    in
    {
      nixosConfigurations = {
        bc250 = host (import ./nixos/hosts/bc250 bc250-nixos);
        bc250-installer = installerFor self.nixosConfigurations.bc250;
        vm = host (import ./nixos/hosts/vm false);
        play = host (import ./nixos/hosts/vm true);
        vm-installer = installerFor self.nixosConfigurations.vm;
      };

      lib.buildRelease =
        {
          board,
          channel,
          version,
          url,
          keyring,
        }:
        assert builtins.elem board [
          "vm"
          "bc250"
        ];
        assert builtins.elem channel [
          "development"
          "testing"
          "stable"
        ];
        # The installer_ prefix leaves 26 characters in the GPT partition label.
        assert builtins.match "[0-9][a-zA-Z0-9.-]{0,25}" version != null;
        assert builtins.match "https?://[^/@[:space:]]+(/[^[:space:]]*)?" url != null;
        assert builtins.isPath keyring && builtins.readFileType keyring == "regular";
        assert builtins.hashFile "sha256" keyring != builtins.hashString "sha256" "";
        let
          public = builtins.path {
            path = keyring;
            name = "public.gpg";
          };
          notesFile = ./release + "/notes/${board}/${channel}/${version}.txt";
          notes = builtins.pathExists notesFile && builtins.readFileType notesFile == "regular";
          console = self.nixosConfigurations.${board}.extendModules {
            modules = [
              {
                system.image.version = version;
                gabeStation.update = {
                  enable = true;
                  inherit channel url;
                  keyring = public;
                  notes = if notes then notesFile else null;
                };
              }
            ];
          };
          installer = installerFor console;
          image = { config, ... }: "${config.system.build.image}/${config.image.filePath}";
        in
        linuxPkgs.linkFarm "gabe-station-${board}-${channel}-${version}" (
          {
            "disk.raw.zst" = image console;
            "installer.raw.zst" = image installer;
            inherit (console.config.system.build) release;
            system = console.config.system.build.toplevel;
            installer = installer.config.system.build.toplevel;
            "public.gpg" = public;
            "identity.json" = builtins.toFile "identity.json" (
              builtins.toJSON {
                inherit
                  board
                  channel
                  version
                  url
                  ;
              }
            );
          }
          // nixpkgs.lib.optionalAttrs notes {
            "notes.json" = console.config.system.build.releaseNotes;
          }
        );

      apps.x86_64-linux.vm = {
        type = "app";
        program = nixpkgs.lib.getExe (vmRunner false self.nixosConfigurations.vm);
        meta.description = "Boot the virtual machine host in QEMU";
      };

      apps.x86_64-linux.play = {
        type = "app";
        program = nixpkgs.lib.getExe (vmRunner true self.nixosConfigurations.play);
        meta.description = "Start Steam and Gamescope in a QEMU window";
      };

      checks.x86_64-linux =
        let
          testLib = import ./tests/lib.nix {
            pkgs = linuxPkgs;
            host = self.nixosConfigurations.vm;
            inherit installerFor;
            vmRunner = vmRunner false;
          };
        in
        {
          bc250 = self.nixosConfigurations.bc250.config.system.build.bc250Check;
          gabe-control = self.packages.x86_64-linux.gabe-control;
          health = import ./tests/health.nix testLib;
          installer = import ./tests/installer.nix testLib;
          pairing = import ./tests/pairing.nix testLib;
          recovery = import ./tests/recovery.nix testLib;
          session = import ./tests/session.nix testLib;
          service = import ./tests/service.nix testLib;
          slots = import ./tests/slots.nix testLib;
          steam-update = import ./tests/steam-update.nix testLib;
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
