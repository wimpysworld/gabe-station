<h1 align="center">
  <img src="pages/icon.svg" width="256" height="256" alt="">
  <br>
  Gabe Station
</h1>

Gabe Station is a NixOS-based immutable Steam console operating system for the AMD BC-250. NixOS builds the image, and the running console has no Nix tools.

The project is in early development. The console starts Steam in Gaming Mode, but it has run only in a virtual machine, never on the board. [docs/gaming-mode.md](docs/gaming-mode.md) explains the session and what happens when Steam fails.

## Build

You need [Nix](https://nixos.org/download/) with flakes enabled on `x86_64-linux`. You do not need a BC-250.

Check that every host evaluates, and test the system slots, the storage, the updates, the service and the installer in QEMU. This needs KVM:

```sh
nix flake check
```

Build the compressed disk image for one host:

```sh
nix build .#nixosConfigurations.vm.config.system.build.image
```

The `bc250` image contains Steam, which has an unfree licence. The first build compiles the session packages, because no binary cache has them.

## Run the virtual machine

```sh
nix run .#vm
```

Press `Ctrl-A`, then `X` to stop it. The `.vm` directory keeps the disk, the firmware state and the serial log of the last boot. Delete it to start again from a new image.

## Use

The [wiki](https://github.com/wimpysworld/gabe-station/wiki) has the guides for players: [install and repair](https://github.com/wimpysworld/gabe-station/wiki/Install-and-repair), [Gaming Mode](https://github.com/wimpysworld/gabe-station/wiki/Gaming-Mode), [updates and recovery](https://github.com/wimpysworld/gabe-station/wiki/Updates-and-recovery), and [control with `gabectl`](https://github.com/wimpysworld/gabe-station/wiki/Control-with-gabectl). Its pages are in `wiki/`, and a merge to `main` publishes them.

The installer has run only in QEMU. Do not use it on a real disk yet.

## Hosts

| Host | Target |
| --- | --- |
| `vm` | QEMU virtual machine, with substitutes for Steam and the compositor |
| `bc250` | AMD BC-250 board, without board drivers yet |
| `vm-installer`, `bc250-installer` | USB media that installs or repairs that host |

The `vm` and `bc250` hosts share the settings in `nixos/modules/appliance.nix` and the disk layout in `nixos/modules/image.nix`. The media in `nixos/installer` has a layout of its own, and writes the layout of the host to the disk that you choose.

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
| `/etc/localtime`, the time zone that Steam sets | `/storage/system/localtime` | Root writes, everyone reads |

`/storage/system` also has root-only directories for the hardware profile, swap and update records. Nothing uses the last two yet.

`/storage/system/format` records the version of this layout. A release that needs a different version stops before the session starts, and leaves the data unchanged. The boot also stops if the storage partition is missing.

## Design

| Document | Content |
| --- | --- |
| [docs/gaming-mode.md](docs/gaming-mode.md) | The Steam session, and the results that Steam Settings gets for an update |
| [docs/service.md](docs/service.md) | `gabe-stationd`, its D-Bus interface, and who can use it |
| [docs/updates.md](docs/updates.md) | The trust rules, the order of the writes, and the trial of a new release |

No host enables updates yet, because no release feed exists.

## Develop

Run `nix develop`, or run `direnv allow` once if you use direnv. Run `just` to list the recipes.

## Licence

[Blue Oak Model License 1.0.0](LICENSE)
