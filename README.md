# Gabe Station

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

## Install from USB

The installer has run only in QEMU. Do not use it on a real disk yet.

Build the media for the board, and write it to a USB drive. `dd` erases the drive that you name:

```sh
nix build .#nixosConfigurations.bc250-installer.config.system.build.image
zstd --decompress --stdout result/*.raw.zst | sudo dd of=/dev/<usb drive> bs=4M conv=fsync status=progress
```

Start the computer from the USB drive. The media checks its copy of the release before it offers a disk, and never lists itself. Each disk shows its model, capacity and serial number.

| Choice | Effect on the disk that you confirm |
| --- | --- |
| Install | Erases the whole disk |
| Repair | Replaces the boot files and both system slots with the release on the media, and keeps the storage partition |

Use the repair when neither system slot starts. `vm-installer` is the same media for the virtual machine host.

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

## Control

`gabectl` controls the console from a shell. [docs/service.md](docs/service.md) explains the service behind it, and who can use it.

| Command | Effect |
| --- | --- |
| `gabectl status` | Shows the releases, the profile, the tests and the newest job |
| `gabectl check` | Looks for a newer release |
| `gabectl stage` | Installs it in the free slot. The console never restarts by itself |
| `gabectl restart <release>` | Restarts into the release that the status shows as next |
| `gabectl rollback` | Starts the previous release at the next restart |
| `gabectl profile <name>` | Selects a hardware profile |
| `gabectl test <name>` | Runs a hardware test |
| `gabectl diagnostics` | Prints a report without private data |

## Updates

`gabeStation.update` stages a signed release in the free slot. No host enables it yet, because no release feed exists. [docs/updates.md](docs/updates.md) explains the trust rules and the order of the writes.

Steam Settings uses the same updater. [docs/gaming-mode.md](docs/gaming-mode.md#updates-from-steam-settings) has the results that Steam gets.

`gabectl status` shows the last result:

| Result | Meaning |
| --- | --- |
| `offline` | The feed did not answer |
| `refused` | The feed has no valid signature from a trusted key, or cannot be read |
| `current <version>` | There is nothing newer |
| `available <version>` | A newer release exists |
| `downloading <version>` | The release is on its way to the free slot |
| `staged <version>` | The release starts at the next restart |
| `rejected <version>` | The newest release failed three starts, or you returned to the previous one. Only a newer release replaces it |
| `unconfirmed <version>` | The running release is still on trial, so nothing was installed. Another request tries again |
| `failed <version>` | The release was not installed. Another request tries again |

### Trials and recovery

A new release has three attempts to start. The console confirms it when the checks of the store, storage, hardware profile, graphics and session have all passed for 30 seconds. The checks repeat until they all pass. The console restarts by itself if one then fails during the 30 seconds, or if the release is not confirmed within three minutes. After the third failure, it starts the previous release.

Nothing restarts a console that hangs completely. Wait five minutes, so that the checks have time to finish. If the screen is still black or frozen, hold the power button until the console turns off, then turn it on again. Each such start uses one attempt, so the fourth start is the previous release.

To choose a release yourself, connect a keyboard and hold the space bar while the console starts. The menu lists the current and the previous release. Each has a second entry with `(Safe)` in its name, which starts without any experimental hardware settings.

A feed is one directory with the files from `config.system.build.release`, their `SHA256SUMS`, and its signature `SHA256SUMS.gpg`.

## Develop

Run `nix develop`, or run `direnv allow` once if you use direnv. Run `just` to list the recipes.

## Licence

[Blue Oak Model License 1.0.0](LICENSE)
