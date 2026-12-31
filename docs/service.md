# Operations service

`gabe-stationd` runs the updates and the hardware operations of the console. `gabectl` and the Control Centre (`gabe-control`) use the same D-Bus interface, `world.wimpys.GabeStation1`. D-Bus starts the service at the first request.

`tests/service.nix` is the evidence. It runs two clients, an unauthorised user, a restart of the service, a rollback and a start without a network in QEMU.

## Interface

| Method | Result | Effect |
| --- | --- | --- |
| `Status()` | JSON | None. It reads only the disk and the memory of the console, so it works without a network |
| `Check()` | Job ID | Looks for a newer release |
| `Stage()` | Job ID | Installs the newest release in the free slot. It never restarts the console |
| `Restart(release)` | None | Restarts the console. `release` must be the `next` release of the status, so the player confirms what starts |
| `Rollback()` | Job ID | Makes the previous release the next one to start |
| `SetProfile(name)` | Job ID | Applies a hardware profile, and saves it when that succeeds |
| `Qualify("confirm")` | None | Restarts the VM once to test `balanced` under load. No other argument grants consent |
| `RunTest(name)` | Job ID | Runs a hardware test |
| `Diagnostics()` | Text | None. The report has no private data |

- The signal `Changed` tells a client to read the status again.
- The errors are `NotAuthorised`, `Busy`, `Refused` and `Failed`, below `world.wimpys.GabeStation1.Error`.
- An incompatible change needs a new interface name, `world.wimpys.GabeStation2`.
- No method takes a path, a command or the address of a feed. A name must be one that the image contains.

## Offline status

`Status()` and `gabectl status --json` include these local readings:

| Field | Meaning |
| --- | --- |
| `storage.totalBytes` | Capacity of the file system that holds `/home/player`, not a system slot |
| `storage.availableBytes` | Space available to the player, excluding reserved blocks. Zero means full |
| `failedUnits` | Number of failed system units from systemd. Only the authorised report lists them |
| `simulated` | The VM simulates the hardware. Space and failed units come from the guest |

The service returns `null` for `storage` if it cannot verify the mount or read its capacity. A failed systemd query gives `failedUnits: null`, not zero. A false `trial` alone does not prove confirmation. The clients also check that the running release appears among the available boot entries.

These readings do not affect [release confirmation](updates.md#trial-of-a-new-release). Only `Diagnostics()` collects logs.

## Jobs

- Only one job runs at a time. The same request returns the running job, and a different one gets `Busy`.
- A systemd unit does the work of each job. The job therefore continues when the client or the service stops. A new service finds the unit and keeps the job ID.
- The status holds the newest job until the console turns off.

## Authorisation

Everyone can read the status. The service asks polkit about each other request, with one action for each operation, such as `world.wimpys.gabestation.stage`. By default, polkit allows root and the player who is at the console, without a password. It refuses everyone else, such as a user who is connected over SSH.

## Rollback

A rollback marks the newest release with no attempts left, so that the boot loader chooses the previous one. The updater reports that release as `rejected` and does not install it again. Only a newer release replaces it. To start it once more, choose it in the boot menu.

## Release notes

`Status()` and `gabectl status --json` include `releaseNotes` for the running `release` and `updateNotes` for the version in `available <version>` or `staged <version>`. Both fields are optional. An absent field means that [verified notes](updates.md#release-notes) are unavailable.

## Hardware

The module of a board lists its operations. The service runs scripts only from the image, never from the storage partition:

```nix
gabeStation.hardware = {
  profiles.balanced = {
    description = "Text that the player sees";
    script = "...";
  };
  tests.memory = {
    description = "Text that the player sees";
    script = "...";
  };
};
```

- Every host has the profile `safe`, which is the default. A board with other profiles must give it a script that undoes their changes.
- Profiles and tests never run while a release is on trial, or from the safe boot entry. After the confirmation, they are available from the next start.
- The VM records the profile before it runs the script. If the script hangs, the next start uses `safe` instead of trying again.
- The `bc250` host has only `safe`. Only the `vm` host simulates tuning and cooling.

In the VM, `gabectl profile balanced` selects the profile without qualifying it. Running `gabectl test load` separately does not count as a pass. To test what the simulated driver sees at boot, run `gabectl qualify --confirm`. The service requires normal cooling, no other operation and the same confirmed release for the next start.

**The VM now uses `load-3`. It discards earlier profile selections and passes.** Start from `safe` and confirm a new test. The VM stores the result in `/storage/system/profiles/selected` (JSON version 1, mode `0600`, root only). A corrupt record or a change to the board UUID, firmware, factory graphics mask, driver or test revision selects `safe`. The image sets `driver` to `vm-${config.system.image.version}`. Change the test revision when the load test changes.

Only the next boot in the same QEMU process can use the recorded consent to start a pending test. The VM records the attempt before it enables cores 3 and 7 or applies `balanced`. If eight cores are already active, it tests them without enabling them again. The driver must see `balanced`. The service checks the known answers for cores 3 and 7 before the load test. After the load, it checks both answers again and verifies the sum across all eight cores and 8 MiB of memory. These checks use simulated results, not measurements from a BC-250.

An interruption, a cooling fault or a failed test restores `safe` without another attempt. The `(Safe)` entry cancels consent. Neither action disables the extra cores in a running QEMU process.

`Status()` and `gabectl status --json` expose `qualification` only in the VM. Read `phase` to distinguish a manual choice (`selected`) from a successful test (`passed`). The other fields are `candidate`, `lastPass`, `attempts` and `reason`. A previous pass does not override a failure. The attempt count is independent of the [release trial](updates.md#trial-of-a-new-release).

The VM also reports `cpu.active` (physical cores, or `0` for an unknown topology) and `cpu.qualified` (a current pass with eight active cores and valid readings). When `cpu.powerOffRequired` is true, stop QEMU completely before trying again. A warm restart preserves the simulated core mask.

The VM replays separate simulated boot records for the factory mask, each extra pair of compute units (CUs) and each combined profile. QEMU does not restart for each pair. Each bit stands for two CUs. Every mask must retain all factory bits. The service excludes a pair if the driver misses it, it receives no work, returns a wrong answer or becomes unstable. A combined profile needs its own pass with the CPU and memory. A pass for a larger mask does not qualify a subset.

Open **Graphics** in the Control Centre or read `graphics` in `gabectl status --json`. Both views are read-only. In the default simulation, Safe has 24 CUs at 16 ms per frame. Performance passes with 40 at 15 ms. Balanced wins with 38 at 14 ms. The service recommends extra CUs only when they beat Safe under sustained load.

To reproduce a failure with KVM, run these commands from the repository root:

```sh
go test ./internal/daemon -run TestIncompatibleTelemetryCannotStartTrial
out=$(nix build .#checks.x86_64-linux.service --print-build-logs --no-link --print-out-paths)
grep '"graphics":' "$out/graphics.log" "$out/pending.log"
```

In `graphics.log`, the first trial passes. The next trial changes only the graphics answer under combined load. Look for `combined graphics failed`. The VM immediately restores `safe` with 24 CUs. Eight cores remain active but unqualified. A warm restart keeps the warning and the VM refuses a retry. In `pending.log`, a fresh QEMU process starts with six cores and the same failure reason. The check verifies that the boot entries stay unchanged and that the player keeps the test files in their home directory.

In the VM, open **Cooling** in the Control Centre or run `gabectl status --json` and inspect `cooling`. A missing reading is `null`. The `reason` field tells you why the VM refuses `balanced` and the tests. Other hosts omit `cooling`.

The VM checks `/run/simulated-sensors.json` before it applies `balanced` (including at boot) or starts a test. The file must identify a BC-250 with unmodified P3.00 firmware and the frequency and idle fixes from the image. The VM also checks the governor, fan owner, fan speed and temperatures.

Six physical cores require mask `0x77` and a 116-byte System Management Unit (SMU) table. Eight require mask `0xff`, a 136-byte table and `eightCoreFirmware: true`. Qualification requires that firmware flag even when starting with six cores. If the topology, firmware or table layout is incompatible, the VM hides both temperatures because the offsets can be wrong.

The systemd unit `gabe-station-cooling.service` monitors experiments without a client. If the fan speed disappears during `load`, the monitor stops the test, saves `safe` and retries the memory reset until it succeeds.

The tests `memory-512-dynamic`, `memory-4`, `memory-6` and `memory-8` simulate a dynamic 512 MiB split and 4, 6 and 8 GiB splits. They use real swap and zswap in the guest. Selecting `safe` clears the split and turns both off. The VM keeps the 16 GiB swap file at `/storage/system/swap/memory` for reuse.

## Diagnostics

The report has the status, the board and firmware versions, the space on the storage partition, the failed units, and the log of this start. The service removes network and Bluetooth names, network addresses, serial numbers, the machine ID, account names, email addresses and Steam IDs. Read the report before you publish it, because a log can contain text that no rule knows.
