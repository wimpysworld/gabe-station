# Private rehearsal and first BC-250 session

**BC-250: NOT RUN.** Every physical check below starts at NOT RUN. Only the operator at the bench writes media, installs the image or interrupts power. Use a spare board disk and a test account. This candidate has no public feed. Keep the images private.

## Identify the candidate

Use the private bundle with `mirror/`, `trust/` and `evidence/`. The source for all four development releases is `1545f9e36f114c58ee4e38bafb56730539c3eed1`. These are the **compressed** files in `mirror/r2/bc250/development/0.1.0/`:

| File | Bytes | SHA-256 |
| --- | ---: | --- |
| `installer.raw.zst` (USB) | 5944129837 | `4cfc39dd7823468b26f969e9be63b33621e3031b8bf1a607b70cf6acda2f15eb` |
| `disk.raw.zst` (whole console disk, not USB) | 2960539566 | `c32e141c012097ca7562c0e6665238e7e5c77665cf6f972d97e2c239c0e23777` |

On x86-64 Linux, use Bash, Git, Nix with flakes, Python 3.11+, GNU coreutils, GnuPG, jq and zstd. Start in the **bundle root**. Compare the revision and file records with `mirror/github/bc250-development-0.1.0/index.json`. Check the public exports against these independent pins before trusting any script or image:

```bash
set -euo pipefail
bundle=$PWD
sha256sum --check <<'EOF'
b54bff6bc856bd8895035b2aa2acd310b70bab25bda85a5cdcf01e7e0d2018e9  trust/bc250.gpg
68fe891127bc2b84368c009add38516431d54aac29936219c251c8b7caa2e77d  trust/vm.gpg
EOF
gpgv --keyring "$bundle/trust/bc250.gpg" evidence/SHA256SUMS.gpg evidence/SHA256SUMS
sha256sum --check evidence/SHA256SUMS
```

The board key signs the evidence. Each target has its own disposable key for all its versions. Neither is a production key. Stop on any discrepancy. Never take the trust anchor from the mirror.

## Verify or rebuild

In the same shell, change to a clean clone at the commit that contains this guide and the extended installer test. Keep the checkout and logs outside the mirror. If you have no retained bundle, start here with `set -euo pipefail` and generate fresh keys below.

```bash
test -z "$(git status --porcelain)"
tests=$(git rev-parse HEAD)
work=$(mktemp -d)
git clone --no-hardlinks . "$work/source"
cd "$work/source"
git switch --detach 1545f9e36f114c58ee4e38bafb56730539c3eed1
sha256sum flake.lock
```

For the retained candidate, keep `bundle` as above. To make a **different** private set instead, use the following block. Fresh public keys change the images. Record new digests and repeat all tests before using those images. Keep private keys outside the checkout, mirror, evidence and Nix store.

```bash
bundle=$work/fresh
mkdir -p "$bundle/trust"
for board in bc250 vm; do
  mkdir -m 700 "$work/$board"
  gpg --no-options --homedir "$work/$board" --batch --pinentry-mode loopback --passphrase '' \
    --quick-generate-key "Private $board" ed25519 sign 1d
  gpg --no-options --homedir "$work/$board" --export > "$bundle/trust/$board.gpg"
done
```

Run this for either set. Leave `action` at `verify` for retained files. Set it to `stage` once for an empty mirror. Do not run a server.

```bash
release() {
  local board=$1 version=$2 host=$3
  local args=(--board "$board" --channel development --version "$version"
    --url "http://$host:8000/$board/development/current"
    --trust "$bundle/trust/$board.gpg" --mirror "$bundle/mirror")
  if [[ $action == stage ]]; then
    python3 -B release/stage.py stage "${args[@]}" --signing-home "$work/$board"
  fi
  python3 -B release/stage.py verify "${args[@]}"
}
action=verify
release bc250 0.1.0 127.0.0.1
for version in 1 2 3; do
  release vm "$version" 10.0.2.2
done
```

Require four successful verifications. Each compares the release with its Nix build, checks both signatures and compares both mirror layouts. The top-level feed checksums cover only the EFI and store pair. Use `mirror/github/<board>-development-<version>/index.json` for every size and digest, including disk and USB. Read each adjacent `audit.json`. [Redistribution blockers](updates.md#what-blocks-redistribution) still apply after verification.

For the original bundle with its clean `source/`, run these in a subshell. Require identical rebuilt outputs, rejection of invalid signatures and an audit that still refuses redistribution. Require only `safe` on the board, no simulated driver and no qualification or cooling service. Compare the firmware, kernel and Mesa versions with the board record.

```bash
(
  cd "$bundle"
  bash evidence/reproduce.sh
  bash evidence/test-signatures.sh
  bash evidence/check-licences.sh
  bash evidence/profiles.sh
)
```

Keep the revision, lock digest, independent exports, signed indices, audits, commands, exit codes and logs together. Keep signing homes out. Verify the evidence again after transfer.

## Replay in QEMU

For the retained bundle, use KVM, `sfdisk` and `mcopy`. From the candidate checkout run the signed host script with a new output directory:

```bash
runner=$(nix build --no-link --print-out-paths --impure --expr '
  let f = builtins.getFlake (toString ./.);
      p = import f.inputs.nixpkgs {system="x86_64-linux";};
  in p.callPackage ./pkgs/vm {image="unused";}')
python3 -u "$bundle/evidence/exact-vm/smoke.py" "$bundle" \
  "$runner/bin/gabe-station-vm" "$work/replay" |& tee "$work/replay.log"
```

Check for PASS and compare `install.serial.log` and `offline.serial.log` with the passing EHCI replay in `evidence/exact-vm/replay/`. The logs in `evidence/exact-vm/result/` came from a different runner with intermittent xHCI failures.

The script installs the signed VM 1 USB to a blank 64 GiB file. It checks the EFI and store bytes, grows the disk to 80 GiB and starts it offline without USB. Require the same storage UUID and a larger file system. The VM substitutes for Steam and Gamescope. Reaching a login prompt does not prove gameplay.

For the **instrumented** journey, use the commit that contains this guide and the extended [installer check](../tests/installer.nix). Record both revisions:

```bash
git switch --detach "$tests"
git rev-parse HEAD
out=$(nix build .#checks.x86_64-linux.installer --no-link --print-out-paths --print-build-logs)
ls "$out"/*.log
nix flake check --max-jobs 3
```

Require zero exit codes. Read the logs in `$out` and compare them with `evidence/installer/`:

1. In `first.log`, check storage expansion, the simulated client download and the save. Follow signed updates from 1A to 2B to 3A in `stage-two.log`, `stage-three.log` and `confirmed.log`.
2. In `fault.log` and `cold.log`, check that a wrong answer restores `safe` without retrying or changing the boot entries.
3. Check that a separate copy of the verified backup boots release 3 offline in `restored.log`. The test damages both slots and EFI on the stopped original virtual target. In `repaired.log` and `offline.log`, check that USB repair returns to release 1 with the original data, without the backup.

The check uses its own probes, keys and releases. See [updates](updates.md) for fault injection and [the service](service.md#hardware) for simulated readings. Neither the control checks nor [headless Steam](gaming-mode.md) prove controller input or video on a board.

## Prepare the bench (NOT RUN)

1. Record the board revision, stock P3.00 BIOS, factory memory split, cooler, ambient temperature, power supply and limits. Photograph the firmware screen without identifiers. Stop the stock comparison if these differ from the planned configuration. Do not flash firmware or change voltage.
2. Use only `safe`. The board image leaves experimental writes off. Do not load sensor modules, probe unknown registers, tune the fan, change memory allocation or unlock cores. Keep suspend disabled in Steam's power settings. The image does not enforce this. Supervise the console under load.
3. Prepare a keyboard, USB controller, wired network, TV, display cable and adapter, external power meter and independent temperature and fan monitoring. Record shutdown limits for this cooler and supply before applying load. Shut down immediately on a stalled fan, missing telemetry or a temperature or power limit breach. Do not wait for recovery if cooling fails. Stop the run on wrong answers, a reset or corruption. Record missing data as unknown, never zero.
4. Disconnect valuable drives. Bring a spare USB stick, a disposable SSD (64 GiB or larger), a second SSD of identical byte capacity for restore and encrypted backup space. Allow room for the games on both disks. On a Linux workstation run `lsblk -d -o PATH,MODEL,SERIAL,SIZE,TRAN` before and after insertion. Match the physical label and serial number twice. If identification is ambiguous, stop.

### Capture a private run

For a live board capture, prepare a separate test build with an authorised local shell for the player and a mount for the private volume. The stock Gaming Mode and maintenance screens provide neither a shell nor automatic mounting.

From the checkout that contains this guide, build on the x86-64 Linux workstation with Go 1.26 or later. Copy the binary to a separate, encrypted volume that supports Unix permissions and execution. Use its mount point in place of `/mnt/private`.

```bash
CGO_ENABLED=0 go build -o /mnt/private/gabe-bench ./bench
```

Rehearse without a console. These files stand in for `gabectl status --json`, `gabectl diagnostics` and `/etc/gabe-station/bc250.json`:

```bash
sample=$(mktemp -d)
status='{"release":"1","profile":"safe","qualification":{}}'
printf '%s\n' "$status" > "$sample/status.json"
printf '%s\n' '== status' "$status" '== bios_version' 'P3.00' '== kernel' '6.18.71' > "$sample/diagnostics.txt"
printf '%s\n' '{"kernel":"6.18.71","mesa":"26.3.3","linux-firmware":"20261224"}' > "$sample/bc250.json"
/mnt/private/gabe-bench capture -source simulated -input "$sample" \
  -out /mnt/private -board blue -run rehearsal-01
```

For a live VM use `-source simulated` without `-input`. For a replay of saved observations use `-source recorded -input DIR` with the same file names. The board file is optional for both. Never label a rehearsal as physical.

For a replay, `source` stays `recorded`. A VM's `qualification` object or a true `simulated` flag marks the capture as simulated and rules out `-source physical`. Without either field, a replay has `simulated: null`, not evidence of a physical run.

**On the board only (NOT RUN)**, mount the volume and run this as the local player **before each restart**. Supply the verified SHA-256 of the compressed image used for this run. Omit `-sha256` if unknown. Use invented aliases, never serial numbers, account names or hostnames.

```bash
/mnt/private/gabe-bench capture -source physical -out /mnt/private \
  -board blue -run cold-01 -sha256 "$image_sha256"
```

Use a new run name each time. The command refuses an existing directory. Check `<run>/inventory.json` for the source, UTC capture time, release, profile, BIOS and packaged versions. Missing or unrecognised values are `null`. The command records the release and profile only when each value matches the first `== status` section in the redacted diagnostics. The diagnostic extract records the BIOS date, running kernel and failed unit count. It omits raw status, logs and free text.

If you need the full [redacted diagnostics](service.md#diagnostics), save them separately before restart. Keep them private. Review **all** files manually for remaining identifiers and secrets before sharing. Unmount the volume before removal.

```bash
(umask 077; set -C; gabectl diagnostics > /mnt/private/cold-01-diagnostics.txt)
```

### Log a series offline

Rehearse against the simulated capture above. Each command appends one observation except the last, which reads the log:

```bash
bench=/mnt/private/gabe-bench
run=/mnt/private/rehearsal-01
"$bench" log -run "$run" -event cold-boot -duration 24s -result returned -save intact
"$bench" log -run "$run" -event cold-boot -result hang
"$bench" log -run "$run" -event restart -duration 19s -result returned -save intact
"$bench" log -run "$run" -event round-trip -result returned
"$bench" log -run "$run" -event mixed-load -duration 4h -result interrupted
"$bench" log -run "$run" -event mixed-load -duration 4h -result complete -save intact
"$bench" log -run "$run"
```

Expect zero cold boots and round trips, four hours of load and the original hang. Physical acceptance stays **NOT RUN** for simulated or recorded runs and when the image digest or release is unknown.

For a board series, point `-run` at the directory of the first capture, such as `/mnt/private/cold-01`. Check the board, image and release against that capture each time. Keep the fresh pre-restart captures separately. Start a new series if the board or build changes. If a boot fails before you can collect anything, log the failure on the workstation against the existing series.

- Use `cold-boot` only after a full power-off. A `restart` breaks the streak. Time each boot until Gaming Mode accepts input. Record `returned` only after observing that response. Reopen the test save and record `intact` or `damaged`.
- Count one `round-trip` only after opening Control Centre from Gaming Mode and returning to usable Gaming Mode.
- For `mixed-load`, measure one continuous interval under the [load conditions below](#physical-acceptance-record). Use `complete` only for an uninterrupted interval with a save check. Durations never add together.
- Stop on a failure. Use `-result hang`, `gpu-reset`, `storage-error`, `interrupted` or `failed`. Include elapsed time and save state when known. A failure or damaged save resets all counts. Keep the failed series and start a new one for a retry.

The private `observations.jsonl` records the capture, UTC entry time and result in entry order. Durations are in nanoseconds. The counts show progress, not automatic acceptance.

### Prepare a separate signed update drill (NOT RUN)

The retained 0.1.0 installer points to loopback and its signing key is gone. For update tests, start a separate [fresh build](#verify-or-rebuild). Generate new keys, define `release` and replace the calls starting at `action=verify` with these. Substitute the build host's fixed IPv4 address on the isolated bench network. Both images embed that address and the same fresh board key.

```bash
bench=192.168.50.2
action=stage
for version in 0.1.0 0.1.1; do
  release bc250 "$version" "$bench"
  jq '{revision,url,version,files}' "$bundle/mirror/github/bc250-development-$version/index.json"
done
action=verify
readlink "$bundle/mirror/r2/bc250/development/current"
```

Require two verified releases and `current` pointing to `0.1.1`. Record both new sets of sizes and digests, not the retained values above. Repeat the media checks below and install the **new 0.1.0** on a spare. Back it up before connecting the board to the isolated network.

Only for this drill, serve the private feed on that interface. Keep the network off the Internet. Do not expose the bundle root or supply credentials.

```bash
python3 -m http.server 8000 --bind "$bench" --directory "$bundle/mirror/r2"
```

Expect **Updates** to offer 0.1.1. Stop the server with <kbd>Ctrl</kbd>+<kbd>C</kbd> after staging.

### Make recovery media

Use the verified board installer, not the VM, store or disk image. Check free space for the expanded image. Use a new directory:

```bash
media=$bundle/mirror/r2/bc250/development/0.1.0
usbdir=$(mktemp -d)
zstd -d "$media/installer.raw.zst" -o "$usbdir/installer.raw"
stat -c %s "$usbdir/installer.raw"
ls -l /dev/disk/by-id/usb-*
```

The operator must unmount the stick's partitions and select the **whole spare USB device**, never a partition. The next write erases it. Stop if the expanded image does not fit. Enter its verified persistent path at the prompt:

```bash
read -r -p 'Spare USB by-id path: ' usb
[[ $usb == /dev/disk/by-id/usb-* && $usb != *-part* && -b $usb ]]
lsblk -o PATH,TYPE,MODEL,SERIAL,SIZE,MOUNTPOINTS "$usb"
```

Only after a final identity check, write and read back the exact byte count:

```bash
sudo dd if="$usbdir/installer.raw" of="$usb" bs=4M conv=fsync status=progress
sudo cmp -n "$(stat -c %s "$usbdir/installer.raw")" "$usbdir/installer.raw" "$usb"
```

Keep this stick for repair. A failed comparison means stop and replace the media.

## Install, play and recover (NOT RUN)

1. Boot the USB in UEFI mode with only the spare SSD attached. Choose **1**. Wait for the media check. Match model, serial and size, then select the SSD number. Press <kbd>Enter</kbd> to cancel at disk selection. Only `ERASE` authorises installation. If the write fails, stop and record the screen. At success remove USB and press <kbd>Enter</kbd>.
2. Record first boot time and what Steam shows without a network. Try Wi-Fi setup with a compatible adapter before connecting Ethernet. Set the language, sign in with a test account and restart. Check library capacity against the expanded disk. Pair the controller.
3. Follow the [real client checks](gaming-mode.md#tests-that-need-the-real-client), including signed-in Steam Settings and **Switch to Desktop**. Expect to stay in Gaming Mode. Open **Gabe Station Control Centre** under **Non-Steam**. Use the D-pad and <kbd>A</kbd> to check the release and `safe` profile. Back out with <kbd>B</kbd>.
4. Test **Diagnostics** before a restart loses the log. Match the kernel, board and BIOS in the report to your notes. Record the time, last action, failed units, warnings and any AMDGPU reset. Review [redactions](service.md#diagnostics) and remove residual identifiers, credentials, chat and account data before sharing.
5. Install an owned game with offline support. Finish any first-run downloads and create a named local save. Record progress and settings, then quit cleanly. Enter Steam Offline Mode, disconnect the network, shut down and cold boot. Require the same account, controller pairing and save. Play, save again and reopen it offline.
6. Back up before testing faults. A rollback changes the system, not the shared saves. Repair cannot recover a damaged storage partition.

### Verify a backup and restore it

Shut down cleanly. On a trusted Linux host with automount off, attach the spare disk as the only Gabe Station disk. Identify it again with `lsblk`. Keep all partitions unmounted. Use a fresh directory on a separate encrypted volume with room for the entire disk. The image includes account and pairing secrets.

```bash
umask 077
read -r -p 'Spare SSD by-id path: ' spare
lsblk -o PATH,MODEL,SERIAL,SIZE,MOUNTPOINTS "$spare"
```

When the source matches, run from that directory:

```bash
test ! -e baseline.raw
sudo dd if="$spare" bs=4M status=progress | dd of=baseline.raw bs=4M conv=sparse,excl,fsync
sudo cmp baseline.raw "$spare"
sha256sum baseline.raw > baseline.sha256
```

For a restore drill, disconnect the original. Use a second expendable disk of the same byte size. Recheck the serial and unmount all partitions. The restore overwrites that whole disk. Never attach both copies to a running console because they share partition labels.

```bash
sha256sum -c baseline.sha256
read -r -p 'Empty restore disk by-id path: ' restore
lsblk -o PATH,MODEL,SERIAL,SIZE,MOUNTPOINTS "$restore"
test "$(sudo blockdev --getsize64 "$restore")" = "$(stat -c %s baseline.raw)"
```

After confirming the destination, run:

```bash
sudo dd if=baseline.raw of="$restore" bs=4M conv=fsync status=progress
sudo cmp baseline.raw "$restore"
```

Boot the copy offline on the same board. Require the original save, game, settings and controller. Keep the verified backup disconnected.

### Exercise recovery

- On the first installation there is no previous release. Expect an offline check on the retained candidate. Steam can report "up to date" instead. Use the [separate signed pair](#prepare-a-separate-signed-update-drill-not-run) for the following update test.
- With the separate signed pair, check and stage 0.1.1 in **Updates**, then restart. Verify that 0.1.1 is confirmed. Disconnect the network, choose **Recovery** then **Schedule rollback** and restart. Verify 0.1.0 and reopen the save offline.
- Restart the same isolated bench server with the same signed 0.1.1. Reconnect the console to the isolated network and check again in **Updates**. Require "Release 0.1.1 rejected". Stop the server and disconnect the console.
- Hold <kbd>Space</kbd> during boot to select a working release or its `(Safe)` entry.
- If neither starts, boot the verified USB. Choose **2**, match the installed disk again and type `REPAIR`, never `ERASE`. Remove USB at the prompt and press <kbd>Enter</kbd>. Require the USB release and unchanged player data offline. If storage is missing or the installer refuses the disk, stop. Use the verified backup on a spare, not a fresh installation over the original.
- No watchdog protects this candidate. On a complete hang with stable cooling, wait five minutes, hold the power button until off and start again. After three counted failures the fourth start must use the previous release. This needs two releases. A pre-kernel hang still needs manual intervention. See [trial rules](updates.md#trial-of-a-new-release).

## Physical acceptance record

Mark each run NOT RUN, PASS or FAIL. Record the date, operator, board alias, image digest, expected result, actual result and evidence file. Stop a failing series and retain the first failure. Do not count skipped tests or combine runs from different builds.

| Check | Initial result | Pass condition |
| --- | --- | --- |
| Cold start | NOT RUN | 50 consecutive full power-offs and cold boots to usable Gaming Mode. Record time, save integrity and release each time. |
| Client and controller | NOT RUN | 20 Gaming Mode to Control Centre round trips and back. Test Steam stable and beta, shortcut artwork and uniqueness, focus, button prompts, unplug, reconnect and Bluetooth pairing across restarts. Test the independent maintenance route with <kbd>C</kbd> after five client failures within 15 minutes. |
| Display and sound | NOT RUN | Record each TV, port, cable, adapter and receiver. Cycle TV power and change inputs. Check readable text at 720p, 1080p60 and 4K. Verify actual refresh, HDMI audio, variable refresh, HDR and HDMI-CEC on compatible equipment. List unsupported combinations. |
| Load | NOT RUN | Eight hours continuously mixing CPU, memory, graphics, downloads and games. Check fan response, idle recovery, temperatures and save checksums. No corruption, GPU resets, hangs or unplanned restarts. |
| Graphics | NOT RUN | Verify 32-bit and 64-bit Vulkan and Gamescope, asynchronous compute correctness, Proton, save and offline return. Record driver and allocation errors. |
| Recovery | NOT RUN | On a backed-up spare only, interrupt a signed update during download, slot writes and trial on separate runs. Check [expected starts](updates.md#failure-matrix), retry, rollback, repair, pairing and offline saves. Test signed-in Steam Settings on stable and beta, including errors and restart prompts. |
| Suspend | NOT RUN | Keep suspend disabled until repeated controlled resumes restore display, sound, input, network and the running game without resets or data loss. Record counts and failed peripherals. |
| Watchdog | NOT RUN | On a later diagnostic build inspect `journalctl --dmesg --grep watchdog` and `wdctl`. Detection alone is not proof. Require three unattended trial resets, fallback on start four and no false reset over eight hours before relying on it. Otherwise keep manual recovery. |

### Compare games (NOT RUN)

Run the stock baseline first. Use owned titles with reproducible scenes, for example Doom Eternal (Vulkan), The Witcher 3 (Direct3D 11 via DXVK) and Cyberpunk 2077 (Direct3D 12 via VKD3D-Proton). Verify the renderer in each run. Warm the shader cache, replay the same route three times and keep the raw frame times. Match cooling, ambient temperature, power limits and settings. Measure wall power with the same meter. If a sensor or frame capture is unavailable, record the gap.

Keep three separate results per game. Use the capture for that exact configuration and save the first result without `-baseline`. Compare each later replay with the first. Never pool the samples.

Rehearse on the workstation with the [simulated capture](#capture-a-private-run). These invented values test the import, not a board:

```bash
bench=/mnt/private/gabe-bench
run=/mnt/private/rehearsal-01
(
  umask 077
  set -C
  printf '10\n10\n20\n40\n' > "$run/one.ms"
  printf '10\n20\n10\n40\n' > "$run/two.ms"
  printf '%s\n' '{
    "hardware":"fixture A, 6 cores, 24 CUs, stock mask, 512 MiB, RADV",
    "game":"Demo", "gameBuild":"1", "steamBranch":"stable", "steamBuild":"2",
    "renderer":"dxvk", "proton":"10.0-1", "route":"bridge", "durationSeconds":0.08,
    "resolution":"1920x1080", "refreshHz":60, "preset":"medium",
    "scaling":"100%", "frameCap":"off", "sync":"off",
    "cooling":"fixture fan at 1200 RPM", "ambientC":21, "powerLimitW":120,
    "frameSource":"fixture export, one interval per frame",
    "clockMethod":"fixture monitor, mean of evenly spaced readings",
    "sustainedCPUMHz":3000, "sustainedGPUMHz":null,
    "temperatureMethod":"fixture monitor, maximum over route",
    "peakCPUC":60, "peakGPUC":null,
    "meter":"fixture A", "powerMethod":"manual, meter average and maximum over route",
    "meanWallW":90, "peakWallW":110
  }' > "$run/demo.json"
)
"$bench" benchmark -run "$run" -input "$run/demo.json" -frames "$run/one.ms" -out "$run/one.json"
"$bench" benchmark -run "$run" -input "$run/demo.json" -frames "$run/two.ms" \
  -baseline "$run/one.json" -out "$run/two.json"
```

Expect 50 average FPS, 25 FPS for the 1% low and `null` GPU readings. Both results say `unsuitable` because this simulated capture lacks an image digest.

- For each real replay prepare a fresh input file. Set `renderer` to `vulkan` (native Vulkan), `dxvk` (Direct3D 11) or `vkd3d-proton` (Direct3D 12). Record the Proton version or `native` for a native client without Proton. Include board revision, active cores, CU mask and count, memory split and driver in `hardware`.
- Export the frame-time column in order, one positive finite value per frame in milliseconds, without a header or units. Do not use periodic FPS samples. Name the tool and export method in `frameSource`. Omit `-frames` if unavailable. The ordered samples and statistics then stay `null`.
- Set `durationSeconds` to the length of the replay. The sum of the frame times must be within 1% of that duration. The tool rounds the sum and both limits to the nearest nanosecond and accepts both limits. An export outside this range keeps its samples and statistics but is `unsuitable`, including as a baseline.
- Give the source, sampling interval and calculation for each reading, including manual readings. Measure sustained clocks over the route, not boost limits. Use the same wall meter. Omit missing readings or use `null`, never a placeholder zero.
- The tool divides 1000 by the mean frame time for average FPS. For the 1% low it uses only the slowest 1% of frames, rounding the count up. Median, p95 and p99 are nearest ranks in ascending milliseconds.

Each new private JSON file embeds the inventory, including source, simulation status and profile. The command refuses to overwrite a result. `matched` requires the same known configuration, provenance, replay conditions and measurement methods. Unknown conditions, missing frame times or differences make a direct comparison `unsuitable`. A complete run without a baseline says `not compared`. Matching does not establish physical performance. Keep the original exports and review all text before sharing.

```text
Run / date / evidence / PASS, FAIL or NOT RUN:
Board revision / BIOS / image SHA-256 / kernel / Mesa / firmware:
Profile / active cores / CU mask and count / memory split / driver:
Cooling / fan RPM / ambient °C / power limit W / meter:
Steam branch and build / Proton / game build / API / route / duration:
Resolution / refresh / preset / scaling / frame cap / sync:
Average FPS / 1% low FPS / frame times ms (median, p95, p99):
Sustained CPU and GPU MHz / peak temperatures °C / mean and peak W:
Errors / GPU resets / save comparison / recovery / unsupported devices:
```

Later comparisons are **NOT RUN**. The stock image exposes no experimental controls. On separately qualified builds, compare dynamic 512 MiB with 4, 6 and 8 GiB splits. Record allocation failures. Compare stock, partial and full unlock results per board, including live versus reboot isolation, individual pairs, combined load and cold recovery. Require correct results, reliable telemetry, persistent consent and rollback without loops. Leave untested combinations off. A VM result or a faster board does not qualify another board.

### Review sessions offline

Use the simulated capture, log and two replay results above. Write the report to the encrypted volume, not `/tmp`:

```bash
run=/mnt/private/rehearsal-01
/mnt/private/gabe-bench report -out /mnt/private/rehearsal-01.html \
  -run "$run" -result "$run/one.json" -result "$run/two.json"
```

Open `/mnt/private/rehearsal-01.html` with the browser's **Open File** command. The file works offline on its own. Expect a simulated **FAIL** for the first hang, **NOT RUN** for physical acceptance and two separate, unsuitable replays. Expand the evidence to check the inventory and numbered log entries.

Repeat `-run` for each capture directory. Omit `-result` for a log-only report. The inventory in each result must match exactly one supplied inventory. The report checks replay conditions again, regardless of earlier comparisons. Keep the command with your private evidence. Result numbers follow the order of the `-result` arguments, so you can trace measurements to the original JSON without publishing paths or free text.

To regenerate, run the command with a new output name. The tool refuses to overwrite a file. Review aliases and run names before sharing. Only a simulated series can show **PASS** automatically. Record physical decisions yourself against the [acceptance checklist](#physical-acceptance-record).
