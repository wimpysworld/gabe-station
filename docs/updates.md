# Updates

**Decision:** `systemd-sysupdate` writes releases. It can pair each kernel image with its store in both directions, if Gabe Station runs it in the sequence below. There is no second deployment engine.

`tests/pairing.nix` is the evidence. It installs releases from a local HTTP feed in QEMU, and stops the updater between its writes. `tests/update.nix` covers the signatures and the feeds.

## Trust

- Only the keys in `gabeStation.update.keyring` can sign a release. The updater would otherwise also trust the keys of other distributions that `systemd` ships.
- The signature covers `SHA256SUMS`, which holds the name and the hash of each file. The names contain the board and the channel, so a genuine release for another board or channel never matches.
- The updater installs only a release that is newer than every complete release on the disk. An old signed list therefore cannot downgrade the console. To go back, start the previous release from the disk. That needs no network.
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

## Two constraints of `systemd-sysupdate` 262

- **It frees the store before the kernel image.** A power cut between the two leaves a boot entry without a store. After a rollback, that entry is also the newest one, so it is the default and the console stops in emergency mode. Step 1 is a separate command that runs first and prevents this.
- **It does not finish every interrupted update in one run.** If only the store was staged, the next run publishes the store and then fails. If a write was partial, the next run refuses to start. After a failure, run `vacuum` and then the update once more. This keeps a store that is already complete.

## Space

- The EFI partition of 1 GiB holds two kernel images of 41 MiB at present, and never more than two at a time.
- `dm-verity` needs no partition of its own, because the hash tree can follow the store in the same slot. The largest tree is 97 MiB, so a store must then stay 97 MiB smaller than its 12 GiB slot. Nothing uses `dm-verity` yet.
