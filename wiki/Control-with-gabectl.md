# Control with gabectl

`gabectl` controls the console from a shell. Steam Settings uses the same service for updates, so both always show the same release.

| Command | Effect |
| --- | --- |
| `gabectl status` | Shows game storage, failed units, releases, the hardware profile, tests and the newest job |
| `gabectl check` | Looks for a newer release |
| `gabectl stage` | Installs it beside the running release. The console does not restart |
| `gabectl restart <release>` | Restarts into the release that the status shows as `Next` |
| `gabectl rollback` | Starts the previous release at the next restart |
| `gabectl profile <name>` | Selects a hardware profile |
| `gabectl qualify` | Explains the restart and recovery steps without starting a test |
| `gabectl qualify --confirm` | Restarts the virtual machine once to test `balanced` under load |
| `gabectl test <name>` | Runs a hardware test |
| `gabectl diagnostics` | Prints a report for a fault |

- The console does one job at a time. If another one runs, `gabectl` says so.
- A job continues when you stop `gabectl`. Run the same command again to follow it.
- Everyone can read the status. Only root and the player at the console can use the other commands, so they do not work over SSH as the player.
- The status works without a network.

## Check storage and startup

Open **Overview** in the Control Centre or run `gabectl status`. **Game storage** shows how much space you can use on the drive that holds games and saves. In a virtual machine (VM), the hardware is simulated. The space and failed units belong to the VM, not the computer running it.

- **0 B free** means the drive is full. Free space in Steam under **Settings > Storage**. Do not delete saves.
- **On trial** means the console is still [checking a new release](Updates-and-recovery#a-new-release-is-on-trial). Wait for the checks to finish.
- **Unavailable** means the console could not read a value. It does not mean zero or a successful check.
- **Failed units** counts system tasks that failed. If the count is above zero or a reading is unavailable, open **Diagnostics** or run `gabectl diagnostics` before restarting. The report lists failed units and logs from this start.

## Hardware profiles

`safe` is the only profile for the BC-250 at present. It is the factory setting. Profiles and tests are not available while a release is on trial, or from a `(Safe)` entry in the start menu.

Only the virtual machine can test `balanced`. **If you used an earlier VM image, the new test discards the old result.** In the Control Centre, choose **Hardware**, **Qualify profile: balanced**, then **Restart and test**. This has the same effect as `gabectl qualify --confirm`. The next start must use the current release.

The VM enables two more simulated CPU cores if six are active. It tests all eight cores, memory and graphics together. Check **Overview** or `gabectl status` for **Qualification passed: balanced** or `passed`. Choosing `balanced` by hand shows `selected`, which does not count as a pass.

Open **Graphics** or run `gabectl status` to compare simulated compute units (CUs). These results are read-only. **Active** shows how many CUs are in use now. **Qualified** shows the largest count that passed. **Recommended** shows the fastest stable choice. **Maximum** is the hardware limit in the simulation, not a test result.

In the VM, Safe uses the factory 24 CUs. Performance qualifies all 40, but Balanced delivers each frame in 14 ms instead of 15 ms. The VM recommends 38 CUs.

If the combined test fails, the VM immediately restores `safe` with 24 CUs and shows the reason. **If eight cores remain active or the VM freezes, stop QEMU completely.** A restart leaves eight cores unqualified and the VM refuses another test. A fresh QEMU process starts with six cores. Hold the space bar as you start QEMU again and choose the entry marked `(Safe)`. This cancels the test. A profile test never uses a release attempt.

## Report a fault

`gabectl diagnostics` removes network names and addresses, serial numbers, account names, email addresses and Steam IDs. Read the report before you publish it, because a log can contain private text that no rule knows.
