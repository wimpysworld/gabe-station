# Install and repair

> [!WARNING]
> The installer has run only in a virtual machine. Do not use it on a real disk yet.

## Make the USB drive

No release exists to download, so you build the media yourself. You need [Nix](https://nixos.org/download/) with flakes enabled on `x86_64-linux`. Run these commands in a copy of the [repository](https://github.com/wimpysworld/gabe-station). `dd` erases the drive that you name:

```sh
nix build .#nixosConfigurations.bc250-installer.config.system.build.image
zstd --decompress --stdout result/*.raw.zst | sudo dd of=/dev/<usb drive> bs=4M conv=fsync status=progress
```

## Install or repair

Connect a keyboard, and start the computer from the USB drive. Before the media offers a disk, it checks its own copy of the release. It never lists itself. Each disk shows its model, capacity and serial number, so that you can recognise it.

| Choice | Effect on the disk that you choose | Word to type |
| --- | --- | --- |
| Install | Erases the whole disk, including games and saves | `ERASE` |
| Repair | Replaces the system with the release on the media. Games, saves and settings stay | `REPAIR` |

Any other word cancels, and no disk changes. When the media has finished, remove it and press Enter to restart.

Use the repair when neither release on the console starts. If the previous release still starts, [go back to it](Updates-and-recovery#go-back-to-the-previous-release) instead.
