# Updates

**Decision:** `systemd-sysupdate` writes releases. It can pair each kernel image with its store in both directions, if Gabe Station runs it in the sequence below. There is no second deployment engine.

`tests/pairing.nix` is the evidence. It installs releases from a local HTTP feed in QEMU, and stops the updater between its writes. `tests/update.nix` covers the signatures and the feeds, `tests/health.nix` covers the trial, and `tests/recovery.nix` cuts the power during a real update.

## Trust

Ordinary builds have updates off. There is no public feed, approved production URL or approved public key.

- A feed is one directory with the files from `config.system.build.release`, their `SHA256SUMS`, and its signature `SHA256SUMS.gpg`.
- Only the keys in `gabeStation.update.keyring` can sign a release. The updater would otherwise also trust the keys of other distributions that `systemd` ships.
- The signature covers `SHA256SUMS`, which holds the name and the hash of each file. The names contain the board and the channel, so a genuine release for another board or channel never matches.
- The updater installs only a release that is newer than every complete release on the disk. An old signed list therefore cannot downgrade the console. To go back, use `gabectl rollback`. It starts the previous release from the disk and needs no network.
- The updater writes no more than the size of the free slot. It publishes nothing if a file does not fit or its hash is wrong.

## Release notes

To include notes in a private release, commit `release/notes/<board>/<channel>/<version>.txt` before staging. Write one or two lines of up to 64 printable ASCII characters each. Use LF line endings and no leading or trailing spaces. A final LF is optional.

`lib.buildRelease` puts the same text in the daemon configuration inside the signed store and in `metadata/index.json` as `releaseNotes`. Missing or invalid text leaves the field out. Reading the installed notes needs no network, including after a rollback.

During a check or stage the updater fetches only `SHA256SUMS`, `SHA256SUMS.gpg` and `index.json` from `metadata/` for the notes. Each request has a five-second timeout and a 64 KiB limit. The updater checks the detached signature with the configured keyring, then checks the index hash, board, channel, version and text. It keeps the result in `/run/gabe-station/notes.json` until the next request or shutdown. A feed without verified notes still works. The signed store and kernel pair determine whether the console can install the update.

## Rehearse a private release

Use one long-lived Gabe Station signing identity for normal releases. Keep its secret key in a dedicated GnuPG home with mode `0700`, outside the checkout, Nix store and mirror. Protect the key with a passphrase and keep an encrypted offline backup. Test that you can restore it. Never put secret material in commands, logs or release files.

Obtain the binary public export independently of the mirror and check its fingerprint with the signer. Only the public export goes into the build. Never use the mirror's own `public.gpg` as the trust input.

Use Nix with flakes and an `x86_64-linux` builder. The commands need Bash, GNU `sort` for version ordering, Python 3.11 or later and GnuPG (`gpg` and `gpgv`). Start a fresh shell at the root of a clean Git checkout. Use this disposable, unprotected key only for the rehearsal. The URL points to the host from QEMU. No server runs and nothing is uploaded.

```bash
set -e
work=$(mktemp -d /tmp/gabe.XXXXXXXX)
mkdir -m 700 "$work/signer"
gpg --no-options --homedir "$work/signer" --batch --pinentry-mode loopback \
  --passphrase '' --quick-generate-key "Rehearsal" ed25519 sign 1d
gpg --no-options --homedir "$work/signer" --export > "$work/trusted.gpg"

args=(--board vm --channel development --url http://10.0.2.2:8000/vm/development/current
  --mirror "$work/mirror" --trust "$work/trusted.gpg")
python3 -B release/stage.py stage "${args[@]}" --version 1 --signing-home "$work/signer"
python3 -B release/stage.py stage "${args[@]}" --version 2 --signing-home "$work/signer"
```

Each `stage` command builds, signs and verifies one release. It checks both layouts in their final locations before switching `current`. It then prints the revision, signed index path, SHA-256 digest and path of each indexed file, and redistribution blockers. It does not update a guest. Use `-B` because Python's bytecode cache can make the checkout dirty between commands.

To check either version independently, use the same commit, locked inputs, release arguments and trusted public export. You do not need the signing home.

```bash
python3 -B release/stage.py verify "${args[@]}" --version 1
python3 -B release/stage.py verify "${args[@]}" --version 2
```

For a separate rehearsal, replace `vm` with `bc250` or `development` with `testing` or `stable` in both the arguments and the URL. Each call uses `lib.buildRelease` to set the feed, trust and version before deriving the installer from the console.

### Inspect the mirror

Under `$work/mirror`, both layouts are local directories:

- `r2/<board>/<channel>/<version>/` holds `disk.raw.zst`, `installer.raw.zst`, the unchanged `.store` and `.efi` files and the signed checksums of that pair.
- `metadata/` inside that directory contains `index.json` (revision, locked inputs, identity, object paths, sizes and hashes), `audit.json` and `public.gpg`. A separate detached signature covers the checksums of these three files.
- `github/<board>-<channel>-<version>/` copies only the signed metadata. The [BC-250 rehearsal images](rehearsal.md#identify-the-candidate) exceed the GitHub asset limit. The [R2 layout](../cloudflare/README.md) keeps whole files and requires a multipart upload for the installer.

Use increasing integers per board and channel. Staging checks version order with `sort --version-sort` and atomically replaces `r2/<board>/<channel>/current` only after verification. If staging stops after moving the feed but before switching `current`, repeat the same command with unchanged inputs. It verifies and reuses the signatures. If `current` already points to that version, use `verify` instead. Staging rejects equal and older versions.

### Replace the signing key

A planned handover needs the old signer. In a separate rehearsal, release 1 trusts only the old key. Concatenate the old and new binary public exports for `--trust` and sign release 2 with the old key. Wait for release 2 to start and pass its trial. Sign release 3 with the new key and supply only its public export. A console still on release 1 cannot skip release 2.

If the old key is lost, restore it from a trusted backup before a planned handover. If no backup exists or the key is compromised, stop distribution. Do not rely on the old signer to establish new trust. Recover affected consoles with independently verified installation media that trusts the replacement key.

To exercise those starts, run `nix build .#checks.x86_64-linux.update --print-build-logs` with KVM. The check uses its own local feeds and substitutes for Steam and Gamescope in QEMU. Release 1 refuses the new signature and release 3 refuses the old one. The private BC-250 build and signature checks do not test a board.

### Transfer a release locally

After verification, copy one signed version into a separate directory. Use the same release arguments and an independent public export outside both directories. This step needs neither the build nor the signing home.

```bash
python3 -B release/stage.py transfer "${args[@]}" --version 2 --target "$work/target"
```

The command reads back the R2 objects and GitHub assets, checks both signatures and compares the files with the signed source. For objects above 5,363,466,240 bytes, GNU `split` makes temporary parts. Allow space for the parts and the reassembled file. The command never changes `current`.

After an interruption, repeat the command. It copies incomplete objects again and verifies existing version directories without overwriting them. If a final object differs, keep it for inspection and retry with a fresh target.

### What blocks redistribution

`stage`, `verify` and `transfer` exit zero for a verified **private** release even when they print `Redistribution blocked`. Read `metadata/audit.json` for both runtime closures, the installer payload and the obligations in [licences.json](../release/licences.json). For a Nix build directory with the `system` and `installer` roots, `python3 -B release/audit.py BUILD` prints the report and exits 1 for unresolved rights. Missing or stale evidence, unexpected compatibility tools or signs of Steam account data fail the inventory and stop staging.

Keep both builds private. The BC-250 bootstrap contains the Steam client, not just a launcher. Distribution rights remain unresolved for the client and Valve artwork. The Linux firmware collection lacks notices and has unresolved source obligations. The VM uses substitutes, but both builds still need a review of sources, notices and assets. The reviewed builds contain no Proton payload.

## Switch and withdraw a local offer

Use a fresh [transfer target](#transfer-a-release-locally) and a disposable VM with substitutes. Leave the staging mirror's symlink and the retained BC-250 candidate alone. Serve only the target's `r2/` through a local host that [resolves the pointer](../cloudflare/README.md#resolve-the-current-feed) at the URL in the image.

1. Transfer `vm/development` release 1. Stop unless the transfer verifies both layouts and both signatures against independent trust on read-back. Write the ASCII version and one LF to a temporary regular file beside `$work/target/r2/vm/development/current`. Rename it atomically to `current`. Start the guest on 1 and record a save's checksum.
2. Transfer 2. Copy the target to a disposable directory, damage only the copy of the kernel image for 2 and repeat the transfer to that copy. Verification must fail. Check that `current` still selects the complete feed for 1. Repeat the transfer to the intact target. Only on success, switch to 2 as above.
3. Run `gabectl stage` in the guest, restart and wait for `gabectl status` to show `2 (confirmed)`. Remove only the target's `current` file. Keep both versions. Check that `gabectl check` reports `offline`, with no fallback to 1. Withdrawal leaves staged and installed releases on disk.
4. Disconnect the guest, run `gabectl rollback` and restart. Check that 1 starts with the save intact and 2 stays rejected. Do not point the feed back to 1.
5. Build and sign a correction newer than every complete release on disk, including rejected 2. Reconnect the guest. At its fixed development URL, serve two disposable feeds in turn: release 3 without its store, then the signed checksums for 3 from another channel. Run `gabectl stage` against each. Check that `gabectl status` still shows `Next: 1`. The exit code alone does not tell you which release will start.
6. Transfer and offer the intact development release 3 as above. Run `gabectl stage`, check for `staged 3`, disconnect and restart. In QEMU with substitutes, 3 passed its trial offline and the save checksum matched.

If the console cannot start, connect a keyboard and hold the space bar during startup. Choose the previous release or its `(Safe)` entry to disable experiments. If neither release starts, follow the [repair guide](../wiki/Install-and-repair.md#install-or-repair). See [offline recovery](../wiki/Updates-and-recovery.md#go-back-to-the-previous-release).

Test each board and channel separately. The image fixes the feed URL and the signed filenames include the board and channel. Across VM release 3 for `development`, `testing` and `stable`, only `public.gpg` matched. Both compressed images, the EFI image, the store and all other metadata differed. Never relabel a release.

For [WW-1326](https://linear.app/wimpress/issue/WW-1326), record the board, channel, version, feed URL, revision, locked inputs and independently checked signing key fingerprint. List each destination path, byte count and SHA-256 digest for every R2 object and GitHub asset: `disk.raw.zst`, `installer.raw.zst`, the `.efi` and `.store` pair, both checksum lists and signatures, `index.json`, `audit.json` and `public.gpg`.

Attach the verification results, offline recovery instructions, physical board acceptance, redistribution clearance and explicit approval for those exact files. Copy the approved bytes unchanged. Do not rebuild or sign again. If any digest changes, obtain fresh evidence and approval.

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
