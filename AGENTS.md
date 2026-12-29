# Gabe Station

An immutable NixOS console image for the AMD BC-250 that starts Steam and installs signed updates. A mistake here can stop a console from starting, or lose the saves of a player.

When this file and the code disagree, follow the code and report the difference.

## Prove a change

Each check in `tests/` boots the `vm` host in QEMU and needs KVM. While you work, run only the checks for the area that you change:

| Area | Checks |
| --- | --- |
| Image, slots, kernel image | `slots`, `installer` |
| `storage.nix` | `storage`, `recovery` |
| `update.nix`, `update.sh`, `boot-partition.sh` | `update`, `pairing`, `recovery`, `service`, `steam-update` |
| `health.nix` | `health`, `recovery`, `session` |
| `session.nix` and its scripts | `session`, `steam-update` |
| `service.nix`, `cmd/`, `internal/` | `service`, `steam-update` |

```sh
nix build .#checks.x86_64-linux.update --print-build-logs
```

- Run `nix flake check --max-jobs 3` before you commit a change to code or tests. The limit matters, because one check can run three virtual machines at once. A change to documents only needs no check.
- Read the exit code. The last lines of the output can look like a pass when a check has failed.
- Run `just test` and `just lint` for a change to the Go code. CI does not run `just lint`.
- Format Nix files with `nix run nixpkgs#nixfmt -- <files>`. No check enforces this.
- Build `.#nixosConfigurations.bc250.config.system.build.toplevel` for a change to the session, because the `vm` host has a substitute for Steam and Gamescope, and CI only evaluates `bc250`.

## Rules that protect a console

- Read `docs/updates.md` before you change the updater or the boot entries. The order of the writes, `ProtectVersion=%A` and the attempt count each prevent a console that cannot start.
- Never let a health probe need the network, because a console must confirm a release offline.
- List each service that changes hardware settings in `gabeStation.experiments`, so that it never runs while a release is on trial or from the safe entry.
- Keep the `safe` profile at factory settings, because it is the way back from every other profile.
- Accept only names that the image contains in `gabe-stationd`, never a path, a command or the address of a feed. Give each new operation its own polkit action. `docs/service.md` has the interface.
- Add a path to `persistent` in `nixos/modules/storage.nix` when its data must survive. The console discards every other change at power off.
- Raise `format` in `storage.nix` only when an older release cannot read the new layout, because that release then refuses to start.
- Never write an image to a real disk or run the installer on one. Leave that to the user.

## Traps

- Run `git add --intent-to-add <file>` for each new file, because the flake does not see untracked files.
- All tests share releases 1, 2 and 3 in `tests/lib.nix`. What only one test needs must have no effect on the others.
- Update `vendorHash` in `pkgs/gabe-stationd/default.nix` when the Go modules change.
- Read `docs/gaming-mode.md` before you change an override of Jovian or update that input. Jovian does not support this nixpkgs release, so an update needs a test with the real Steam client.
- Tailor overwrites the files that start with `# Managed by Tailor`, and those with `alteration: always` in `.tailor.yml`. Do not edit them by hand.

## Commits and claims

- End the commit message and the pull request description with `Refs: [WW-<number>](https://linear.app/wimpress/issue/WW-<number>)` when a Linear issue exists.
- Say where a result comes from: a check with substitutes, the real client in QEMU, or a board. Never claim that something works on a BC-250 until it has run on one.
- Update the README, `docs/` and `wiki/` in the same pull request when a change makes them wrong. `wiki/` is for players, and `docs/` is for developers. Never edit the wiki on GitHub, because the workflow then stops publishing.
