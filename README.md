# Gabe Station

Gabe Station is a NixOS-based immutable Steam console operating system for the AMD BC-250. NixOS builds the image, and the running console has no Nix tools.

The project is in early development. The image boots in a virtual machine with a simulated gaming session. It does not run Steam or support the board yet.

## Build

You need [Nix](https://nixos.org/download/) with flakes enabled on `x86_64-linux`. You do not need a BC-250.

Check that every host evaluates, and boot both system slots in QEMU. This needs KVM:

```sh
nix flake check
```

Build the compressed disk image for one host:

```sh
nix build .#nixosConfigurations.vm.config.system.build.image
```

## Run the virtual machine

```sh
nix run .#vm
```

Press `Ctrl-A`, then `X` to stop it. The `.vm` directory keeps the disk, the firmware state and the serial log of the last boot. Delete it to start again from a new image.

## Hosts

| Host | Target |
| --- | --- |
| `vm` | QEMU virtual machine, with a simulated session |
| `bc250` | AMD BC-250 board, without board drivers yet |

Both hosts share the settings in `nixos/modules/appliance.nix` and the disk layout in `nixos/modules/image.nix`.

## Disk layout

| Partition | Size | Content |
| --- | --- | --- |
| EFI | 1 GiB | `systemd-boot`, and one unified kernel image for each release |
| Slot A | 12 GiB | A read-only SquashFS store, labelled `store_<version>` |
| Slot B | 12 GiB | Empty in a new image, labelled `_empty` |
| Storage | 512 MiB, then the rest of the disk | Writable ext4 data that both slots share |

Each kernel image mounts the store that has its own version label. It stops before the session starts if that store belongs to a different build.

## Storage

The first boot expands the storage partition to fill the disk. The console keeps only these paths, and discards every other change at power off:

| Path | Stored in | Access |
| --- | --- | --- |
| `/home`, with games, saves, Proton prefixes, caches and session settings | `/storage/home` | Player |
| `/etc/NetworkManager/system-connections` | `/storage/system/network` | Root only |
| `/var/lib/alsa` | `/storage/system/sound` | Root only |
| `/var/lib/bluetooth` | `/storage/system/bluetooth` | Root only |
| `/etc/machine-id` | `/storage/system/machine-id` | Root writes, everyone reads |

`/storage/system` also has root-only directories for hardware profiles, swap and update records. Nothing uses them yet.

`/storage/system/format` records the version of this layout. A release that needs a different version stops before the session starts, and leaves the data unchanged. The boot also stops if the storage partition is missing.

## Develop

Run `nix develop`, or run `direnv allow` once if you use direnv. Run `just` to list the recipes.

## Licence

[Blue Oak Model License 1.0.0](LICENSE)
