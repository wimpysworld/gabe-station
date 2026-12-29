# Control with gabectl

`gabectl` controls the console from a shell. Steam Settings uses the same service for updates, so both always show the same release.

| Command | Effect |
| --- | --- |
| `gabectl status` | Shows the releases, the hardware profile, the tests and the newest job |
| `gabectl check` | Looks for a newer release |
| `gabectl stage` | Installs it beside the running release. The console does not restart |
| `gabectl restart <release>` | Restarts into the release that the status shows as `Next` |
| `gabectl rollback` | Starts the previous release at the next restart |
| `gabectl profile <name>` | Selects a hardware profile |
| `gabectl test <name>` | Runs a hardware test |
| `gabectl diagnostics` | Prints a report for a fault |

- The console does one job at a time. If another one runs, `gabectl` says so.
- A job continues when you stop `gabectl`. Run the same command again to follow it.
- Everyone can read the status. Only root and the player at the console can use the other commands, so they do not work over SSH as the player.
- The status works without a network.

## Hardware profiles

`safe` is the only profile for the BC-250 at present. It is the factory setting. Profiles and tests are not available while a release is on trial, or from a `(Safe)` entry in the start menu.

## Report a fault

`gabectl diagnostics` removes network names and addresses, serial numbers, account names, email addresses and Steam IDs. Read the report before you publish it, because a log can contain private text that no rule knows.
