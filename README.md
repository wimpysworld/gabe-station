# Gabe Station

Gabe Station is a NixOS-based immutable Steam console operating system for the AMD BC-250. NixOS builds the image, and the running console has no Nix tools.

The project is in early development. The hosts evaluate and build, but there is no bootable image yet.

## Build

You need [Nix](https://nixos.org/download/) with flakes enabled on `x86_64-linux`. You do not need a BC-250.

Check that every host evaluates:

```sh
nix flake check
```

Build the system for one host:

```sh
nix build .#nixosConfigurations.vm.config.system.build.toplevel
```

| Host | Target |
| --- | --- |
| `vm` | QEMU virtual machine |
| `bc250` | AMD BC-250 board, without board drivers yet |

Both hosts share the settings in `nixos/modules/appliance.nix`.

## Develop

Run `nix develop`, or run `direnv allow` once if you use direnv. Run `just` to list the recipes.

## Licence

[Blue Oak Model License 1.0.0](LICENSE)
