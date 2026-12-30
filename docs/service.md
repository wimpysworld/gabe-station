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

The module of a board lists its operations. The script is a part of the image, and the storage partition holds only the name of the profile:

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
- The profile is saved after its script has succeeded, so a profile that stops the console is not applied again.
- The `bc250` host has only `safe`. Only the `vm` host simulates tuning and cooling.

In the VM, open **Cooling** in the Control Centre or run `gabectl status --json` and inspect `cooling`. A missing reading is `null`. The `reason` field tells you why the VM refuses `balanced` and the tests. Other hosts omit `cooling`.

The VM checks `/run/simulated-sensors.json` before it applies `balanced` (including at boot) or starts a test. The file must identify a BC-250 with unmodified P3.00 firmware and the frequency and idle fixes from the image. The VM also checks the governor, fan owner, fan speed and temperatures.

The systemd unit `gabe-station-cooling.service` monitors experiments without a client. If the fan speed disappears during `load`, the monitor stops the test, saves `safe` and retries the memory reset until it succeeds.

The tests `memory-512-dynamic`, `memory-4`, `memory-6` and `memory-8` simulate a dynamic 512 MiB split and 4, 6 and 8 GiB splits. They use real swap and zswap in the guest. Selecting `safe` clears the split and turns both off. The VM keeps the 16 GiB swap file at `/storage/system/swap/memory` for reuse.

## Diagnostics

The report has the status, the board and firmware versions, the space on the storage partition, the failed units, and the log of this start. The service removes network and Bluetooth names, network addresses, serial numbers, the machine ID, account names, email addresses and Steam IDs. Read the report before you publish it, because a log can contain text that no rule knows.
