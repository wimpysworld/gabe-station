# Updates

**Decision:** `systemd-sysupdate` writes releases. It can pair each kernel image with its store in both directions, if Gabe Station runs it in the sequence below. There is no second deployment engine.

`tests/pairing.nix` is the evidence. It installs releases from a local HTTP feed in QEMU, and stops the updater between its writes. `tests/update.nix` covers the signatures and the feeds, `tests/health.nix` covers the trial, and `tests/recovery.nix` cuts the power during a real update.

## Trust

- A feed is one directory with the files from `config.system.build.release`, their `SHA256SUMS`, and its signature `SHA256SUMS.gpg`.
- Only the keys in `gabeStation.update.keyring` can sign a release. The updater would otherwise also trust the keys of other distributions that `systemd` ships.
- The signature covers `SHA256SUMS`, which holds the name and the hash of each file. The names contain the board and the channel, so a genuine release for another board or channel never matches.
- The updater installs only a release that is newer than every complete release on the disk. An old signed list therefore cannot downgrade the console. To go back, use `gabectl rollback`. It starts the previous release from the disk and needs no network.
- The updater writes no more than the size of the free slot. It publishes nothing if a file does not fit or its hash is wrong.

## Slot identity

- The release version names both parts: `gabe-station_<version>.efi` on the EFI partition, and the partition label `store_<version>`.
- A slot is free when its label is `_empty`.
- The updater must protect the version that runs now (`ProtectVersion=%A`). Without that setting, an update after a rollback overwrites the running store, because the running release is the oldest one.
- The kernel image still compares the store with its own build, so a wrong store never starts.

## Order of writes

1. Remove the kernel image of every release but the running one.
2. Clear the label of the other slot.
3. Write the new store. Its partition has the new label, but a "partial" and then a "pending" type.
4. Write the new kernel image with the name `.sysupdate.pending.*`, which `systemd-boot` ignores.
5. Give the store partition its normal type.
6. Rename the kernel image. Only now can `systemd-boot` select the release.

`systemd-sysupdate` does steps 2 to 6 in the order of its transfer file names, so the store transfer comes before the kernel transfer.

## Trial of a new release

The updater installs a kernel image as `gabe-station_<version>+3-0.efi`: three attempts left, none done. `systemd-boot` lowers the count before each start. It stops choosing the release by itself when no attempts are left.

While the boot loader counts, `gabe-station-health.service` runs every script in `gabeStation.health.probes`. All of them must pass, and keep passing for 30 seconds, within 3 minutes. The service then lets `systemd-bless-boot` remove the count. If a probe fails during the 30 seconds, or never passes, the console restarts.

| Probe | Default |
| --- | --- |
| `store` | The running store belongs to this kernel image |
| `storage` | The home directory is mounted and the storage partition accepts a write |
| `profile` | No service in `gabeStation.experiments` runs |
| `graphics` | A graphics processor has a driver |
| `session` | The interface of Steam runs |

- No probe can need the network. The maintenance screen must not make the `session` probe pass.
- List each service that changes hardware settings in `gabeStation.experiments`. Such a service does not start while the boot loader counts, so its first chance is the start after the confirmation. It also never starts from the safe entry.
- The updater refuses to stage a release while the running one is on trial, because the other slot then holds the only release that is known to work.
- `systemd-boot` does not count a read-only file, so the kernel image must stay writable.
- A hang needs a reset from the player. No hardware watchdog is set up, because none has been tested on a BC-250.
- The installer writes a release without a count, because the disk then holds no other release.

## Two constraints of `systemd-sysupdate` 262

- **It frees the store before the kernel image.** A power cut between the two leaves a boot entry without a store. After a rollback, that entry is also the newest one, so it is the default and the console stops in emergency mode. Step 1 is a separate command that runs first and prevents this.
- **It does not finish every interrupted update in one run.** If only the store was staged, the next run publishes the store and then fails. If a write was partial, the next run refuses to start. After a failure, run `vacuum` and then the update once more. This keeps a store that is already complete.

## Failure matrix

Every row runs in QEMU for each pull request. In every row, a complete release starts afterwards, and the checksums of a set of saves on the storage partition stay the same.

| Failure | What starts next | Test |
| --- | --- | --- |
| Power cut halfway through the store | The old release | `recovery` |
| Power cut after the store, before the kernel image | The old release | `recovery` |
| Power cut halfway through the kernel image | The old release | `recovery` |
| Power cut after the store is published, before the boot entry | The old release | `pairing` |
| Power cut directly after the update | The new release | `recovery` |
| Power cut during the first start of the new release | The new release, one attempt less | `recovery` |
| Power cut directly after the confirmation | The new release | `recovery` |
| Full boot partition | The old release | `recovery` |
| Full storage partition | The new release, which can still be confirmed | `recovery` |
| Store larger than the slot | The old release | `update` |
| Unsigned, wrongly signed, old, damaged or missing feed | The old release | `update` |
| Three failed confirmations, or three resets during a hang | The old release | `health` |

- After each interrupted update, the same request runs again and continues. `recovery` does this from slot A to B and from B to A, and `pairing` does A to B to A with one disk.
- A failed check prints the console log of every start, the partition labels and types, and the boot entries. GitHub keeps them in the log of the `Check Flake` job.
- A cut stops the virtual machine, so everything that the guest had not written is lost. The disk of the host keeps running. This does not show how a real drive behaves when it loses power.

## Space

- The EFI partition of 1 GiB holds two kernel images of 41 MiB at present, and never more than two at a time.
- `dm-verity` needs no partition of its own, because the hash tree can follow the store in the same slot. The largest tree is 97 MiB, so a store must then stay 97 MiB smaller than its 12 GiB slot. Nothing uses `dm-verity` yet.
