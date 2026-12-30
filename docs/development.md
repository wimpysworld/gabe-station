# Development

How to build Gabe Station, run it in a virtual machine, and find your way around the image. The [player guides](https://github.com/wimpysworld/gabe-station/wiki) are in the wiki.

Run `nix develop`, or run `direnv allow` once if you use direnv. Run `just` to list the recipes.

## Build

For signed development media, follow the [private rehearsal and first BC-250 session](rehearsal.md). It distinguishes the staged images from the instrumented tests.

You need [Nix](https://nixos.org/download/) with flakes enabled on `x86_64-linux`. You do not need a BC-250.

Check that every host evaluates, and test the system slots, the storage, the updates, the service and the installer in QEMU. This needs KVM:

```sh
nix flake check
```

To replay the [simulated hardware checks](service.md#hardware) in QEMU, run:

```sh
nix build .#checks.x86_64-linux.service --print-build-logs
```

The check verifies that the default virtual disk has too little space for the 16 GiB swap file. It then grows the virtual disk to 64 GiB and checks all four memory splits.

The check simulates a stopped fan after the VM restores `balanced`, before the first client connects. It then removes the fan speed reading during a load test after the client disconnects. In both cases the VM must restore `safe` without a client request.

The check also follows a profile test through its planned restart. It cuts power during a separate run and checks that the VM starts with `safe` without retrying. It checks the saves and boot entries, then tests a disk on another virtual board, a corrupt record and an incompatible update. These checks do not test a BC-250.

Build the compressed disk image for one host:

```sh
nix build .#nixosConfigurations.vm.config.system.build.image
```

The `bc250` image contains Steam, which has an unfree licence. The first build compiles the session packages, because no binary cache has them.

Build the full-screen Control Centre separately from the image:

```sh
nix build .#gabe-control
```

Run `./result/bin/gabe-control` in a graphical session with X11 or XWayland. The Control Centre needs [`gabe-stationd`](service.md) on the system bus to read the console status and run operations.

The image includes the Control Centre. See [Gaming Mode](gaming-mode.md) for the Steam shortcut, the maintenance screen and the checks that need a signed-in client.

## Run the virtual machine

```sh
nix run .#vm
```

It opens no window. The terminal shows the serial console, and the `vm` host has substitutes for Steam and the compositor. Press `Ctrl-A`, then `X` to stop it. The `.vm` directory keeps the disk, the virtual board UUID, the firmware state and the serial log of the last boot. Delete it to start again from a new image.

If storage refuses both to save a reset and to remove the old permission, stop QEMU and run `nix run .#vm` again. A warm restart keeps the same launch ID and can still start a pending test.

## Hosts

| Host | Target |
| --- | --- |
| `vm` | QEMU virtual machine, with substitutes for Steam and the compositor |
| `bc250` | AMD BC-250 with AMDGPU, Cyan Skillfish firmware and 32-bit and 64-bit Mesa drivers |
| `vm-installer`, `bc250-installer` | USB media that installs or repairs that host |

The `vm` and `bc250` hosts share the settings in `nixos/modules/appliance.nix` and the disk layout in `nixos/modules/image.nix`. The media in `nixos/installer` has a layout of its own, and writes the layout of the host to the disk that you choose.

The BC-250 system and disk image both build. To check both graphics architectures without a GPU and read the build log, run:

```sh
nix build --no-link .#checks.x86_64-linux.bc250
nix log .#checks.x86_64-linux.bc250
```

The check passed for `x86_64-linux` and `i686-linux`. It checks that both use the same Mesa version and that each loader resolves the dependencies of RADV, RadeonSI and Gamescope WSI. It also checks the firmware files, kernel module versions and 32-bit support. Steam uses Valve's Proton by default. The check verifies prerequisites such as `ntsync`, not gameplay. The QEMU tests use substitutes and nobody has run Gabe Station on a BC-250.

The board uses Linux 6.18 LTS and Mesa from the locked nixpkgs. It takes only packages from `bc250-nixos`, not its service settings. The image records versions and source revisions in `/etc/gabe-station/bc250.json`.

Only the HDMI-CEC package comes from MastaG's CachyOS sources. The image omits the kernel and Mesa patches. Mesa patch `0001` re-enables a broken asynchronous queue on the BC-250 GPU that needs matching kernel patches. Other patches change clock limits or unlock extra compute units. The only profile, `safe`, keeps factory settings.

The image includes the sensor modules but keeps them out of the module tree. Probing the NCT6687 can write to registers. The console leaves the Cyan governor, memory tools and CEC package inactive. It does not apply the ACPI override because modified firmware can supply conflicting tables.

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

`/storage/system` also has root-only directories for the hardware profile, swap and update records. Only the VM memory tests use the swap directory. Nothing uses the update records directory yet.

`/storage/system/format` records the version of this layout. A release that needs a different version stops before the session starts, and leaves the data unchanged. The boot also stops if the storage partition is missing.
