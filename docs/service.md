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

## Jobs

- Only one job runs at a time. The same request returns the running job, and a different one gets `Busy`.
- A systemd unit does the work of each job. The job therefore continues when the client or the service stops. A new service finds the unit and keeps the job ID.
- The status holds the newest job until the console turns off.

## Authorisation

Everyone can read the status. The service asks polkit about each other request, with one action for each operation, such as `world.wimpys.gabestation.stage`. By default, polkit allows root and the player who is at the console, without a password. It refuses everyone else, such as a user who is connected over SSH.

## Rollback

A rollback marks the newest release with no attempts left, so that the boot loader chooses the previous one. The updater reports that release as `rejected` and does not install it again. Only a newer release replaces it. To start it once more, choose it in the boot menu.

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

The VM replaces the plain profile name in `/storage/system/profiles/selected` with a root-only JSON record (version 1, mode `0600`). **Old VM selections no longer apply.** A plain name, a corrupt record or a mismatch in board UUID, firmware, driver or test revision selects `safe`. The image sets `driver` to `vm-${config.system.image.version}` and `test` to `load-2`. Change the test revision when the load test changes.

Only the next boot in the same QEMU process can use the recorded consent to start a pending test. The VM records the attempt before it enables cores 3 and 7 or applies `balanced`. If eight cores are already active, it tests them without enabling them again. The driver must see `balanced`. The service checks the known answers for cores 3 and 7 before the load test. After the load, it checks both answers again and verifies the sum across all eight cores and 8 MiB of memory. These checks use simulated results, not measurements from a BC-250.

An interruption, a cooling fault or a failed test restores `safe` without another attempt. The `(Safe)` entry cancels consent. Neither action disables the extra cores in a running QEMU process.

`Status()` and `gabectl status --json` expose `qualification` only in the VM. Read `phase` to distinguish a manual choice (`selected`) from a successful test (`passed`). The other fields are `candidate`, `lastPass`, `attempts` and `reason`. A previous pass does not override a failure. The attempt count is independent of the [release trial](updates.md#trial-of-a-new-release).

The VM also reports `cpu.active` (physical cores, or `0` for an unknown topology) and `cpu.qualified` (a current pass with eight active cores and valid readings). When `cpu.powerOffRequired` is true, stop QEMU completely before trying again. A warm restart preserves the simulated core mask.

To replay the checks for incompatible readings and the QEMU test with a wrong combined result, run:

```sh
go test ./internal/daemon -run TestIncompatibleTelemetryCannotStartTrial
nix build .#checks.x86_64-linux.service --print-build-logs
```

The service check expects eight active but unqualified cores after the failure and a warm restart. A fresh QEMU process starts with six.

In the VM, open **Cooling** in the Control Centre or run `gabectl status --json` and inspect `cooling`. A missing reading is `null`. The `reason` field tells you why the VM refuses `balanced` and the tests. Other hosts omit `cooling`.

The VM checks `/run/simulated-sensors.json` before it applies `balanced` (including at boot) or starts a test. The file must identify a BC-250 with unmodified P3.00 firmware and the frequency and idle fixes from the image. The VM also checks the governor, fan owner, fan speed and temperatures.

Six physical cores require mask `0x77` and a 116-byte System Management Unit (SMU) table. Eight require mask `0xff`, a 136-byte table and `eightCoreFirmware: true`. Qualification requires that firmware flag even when starting with six cores. If the topology, firmware or table layout is incompatible, the VM hides both temperatures because the offsets can be wrong.

The systemd unit `gabe-station-cooling.service` monitors experiments without a client. If the fan speed disappears during `load`, the monitor stops the test, saves `safe` and retries the memory reset until it succeeds.

The tests `memory-512-dynamic`, `memory-4`, `memory-6` and `memory-8` simulate a dynamic 512 MiB split and 4, 6 and 8 GiB splits. They use real swap and zswap in the guest. Selecting `safe` clears the split and turns both off. The VM keeps the 16 GiB swap file at `/storage/system/swap/memory` for reuse.

## Diagnostics

The report has the status, the board and firmware versions, the space on the storage partition, the failed units, and the log of this start. The service removes network and Bluetooth names, network addresses, serial numbers, the machine ID, account names, email addresses and Steam IDs. Read the report before you publish it, because a log can contain text that no rule knows.
