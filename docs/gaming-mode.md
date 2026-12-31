# Gaming Mode session

**Decision:** Gabe Station uses the session of [Jovian](https://github.com/Jovian-Experiments/Jovian-NixOS), started by `greetd` instead of Jovian's own start-up. The fallback is [Steamix](https://github.com/arunoruto/steamix) with `greetd`. `nixos/modules/session.nix` holds the session.

Jovian packages the session scripts, the Gamescope and the `steamos-manager` that Valve ships, so the Steam client finds what it expects. Steamix writes its own version of that session, and began in August 2026. Both work without a desktop, but Jovian's own start-up does not.

## From power on to Steam

1. `greetd` runs `nixos/modules/session.sh` as `player`, without a password.
2. The script starts Gamescope and then the Steam client. The console has no desktop.
3. On the first start, the client unpacks itself from the copy in the release, and asks for the language, the network and the account. Steam keeps this in `/home`, so later starts skip it.

Before each client start, `steam-launcher` runs [gabe-shortcut](../pkgs/gabe-shortcut) as `player`. It adds a non-Steam shortcut for `/run/current-system/sw/bin/gabe-control` to each existing account. Steam creates the account directory at first sign-in, so a new account gets the shortcut on the next client start.

The helper skips registration while Steam or `steamwebhelper` runs. It preserves existing shortcuts and custom artwork. It skips a locked or malformed `shortcuts.vdf`, or one it cannot read and write back byte for byte. A failure in one account does not block the next account or stop Steam from starting.

A client that stops, for example when the player signs out, starts again by itself. The session script counts the starts. Five starts of the client or of the compositor in 15 minutes are the limit, and the maintenance screen then opens.

| Maintenance control | Effect |
| --- | --- |
| Power button | Turns the console off. The next start tries Steam again |
| Enter, on a keyboard | Tries Steam again |
| N, on a keyboard | Opens the network settings |
| <kbd>C</kbd>, on a keyboard | Starts `gamescope -- /run/current-system/sw/bin/gabe-control` without Steam. Closing the Control Centre returns to maintenance |

After the third short run, Valve's own script unpacks the client again and keeps the old `~/.steam` as `~/dot-steam.bak.<time>`. Games and saves stay in place.

The `session` probe passes when the interface of Steam (`steamwebhelper`) has run for 10 seconds, and the health checks need it to stay for 30 more. The maintenance screen has no such process, so a release that cannot start Steam is never confirmed. A client that downloads its own update for longer than three minutes during a trial also fails the attempt.

`tests/session.nix` uses a substitute client and compositor in QEMU. It checks the shortcut after a client restart. From maintenance, the test checks that Gamescope gets the launch command as `player` and that the trial release stays unconfirmed. The substitute compositor opens no window.

On the development host, the Control Centre ran under Jovian's headless Gamescope without Steam. In QEMU, it ran in Jovian's `steam.run` container with Xvfb. Neither check launched it from the Steam library.

The `bc250` system also ran once by hand in QEMU, with the real Steam client and Gamescope (`--backend headless`), on a new disk and without an account:

- With a network, the client updated itself and showed its sign-in screen. Its interface ran after about 80 seconds.
- Without a network, the interface of the bundled client ran after about 20 seconds. The headless captures were black. A [later QEMU test](#separate-qemu-checks) showed the setup screens without a network adapter. Nobody has checked this on a BC-250.

## Gaming Mode in the development VM

In a manual test on Wayland, [`just play`](development.md#gaming-mode-in-a-window) opened an SDL window in QEMU. Steam updated and reached the sign-in screen. The tester shut down the guest from that screen without signing in.

Only the `play` host uses Zink for OpenGL over Venus and disables the Gamescope Vulkan layer with `ENABLE_GAMESCOPE_WSI=0`. The QEMU guest profile loads `virtio_gpu` in the initial RAM disk.

Without a base layer, Gamescope can show a black window while Steam updates. Before each client start, `steam-launcher` runs `xprop` on the primary `DISPLAY` from `%t/gamescope-environment`. It sets the root property `GAMESCOPECTRL_BASELAYER_APPID` to `769` so that the updater is visible. Steam takes over the property when its interface starts. Failure to set it does not stop Steam.

## Comparison

Each session ran on NixOS 26.11 in QEMU with no desktop installed. A substitute client and compositor replaced Steam and Gamescope. Later tests can use the real Gamescope 3.17: `--backend headless` works in QEMU when the player can open `/dev/udmabuf`. Its normal mode needs a graphics processor.

| | Jovian `b4aac7a` | Steamix `5213ff2` | nixpkgs `6aa7b2c` |
| --- | --- | --- | --- |
| Session scripts | Valve's | Its own, after Valve's | One command line |
| Xwayland servers | 2 | 2 | 1 |
| Login | SDDM, or `greetd` with the overrides below | `greetd` | None of its own |
| Closure of the `vm` host | 6,667 MiB, or 5,813 MiB with the overrides | 5,146 MiB | 4,936 MiB |
| Compressed store | 2,036 MiB with the overrides | 1,922 MiB | Not measured |
| Build time with 16 cores | 7 minutes | 30 seconds | 17 seconds |
| Client stops once | Restarts the client only | Restarts the session | Restarts the session |
| Compositor stops | Restarts the session | Restarts the session | Restarts the session |
| Client stops at every start | Tries for ever, and unpacks a new client after each three failures | Stops after 5 failures, with an empty screen | Stops after 5 failures, with an empty screen |
| Desktop action | SDDM: stops at a login screen that needs a keyboard. `greetd`: no effect | Starts Gaming Mode again | None |
| Update command for Steam | `holo-update` and `steamos-update`, which look for a Nix profile | None | None |

The closures include NetworkManager, PipeWire and BlueZ. The console without them is 1,352 MiB, and each system slot has 12 GiB. Jovian takes longer to build because `cache.nixos.org` has none of its packages.

## Required overrides

Jovian supports only `nixos-unstable`, and its module stops the evaluation on 26.11. An update of either input therefore needs a full test.

| Override | Reason |
| --- | --- |
| Import only `modules/jovian`, `modules/steam` and `modules/steamos` | Leaves out the Steam Deck and Steam Machine modules, Decky, and the version check |
| Leave `jovian.steam.autoStart` off, and start `start-gamescope-session` with `greetd` | Removes SDDM and the desktop action that leads to its login screen |
| Set the session type to `wayland` and its class to `user` for `greetd` | `greetd` marks its session as a login screen on a `tty`. SDDM marks it as a Wayland session of the user, which Valve's software expects |
| Remove `PATH` from the `gamescope-session` user service | NixOS sets a short `PATH` that hides the programs of the system |
| Turn off `services.orca` and `services.speechd` | Voices for the desktop screen reader take 645 MiB |
| Remove the swap limits of `earlyoom` | It stops at every start when the console has no swap |
| Turn off `enableAutoMountUdevRules`, `enableZram` and `enableDefaultCmdlineConfig` in `jovian.steamos` | They enable automatic SD card mounts, compressed swap that crashes some BC-250 boards, and kernel settings for Valve's hardware |
| Remove `[update_bios]` and `[update_dock]` from the patched `platform.toml` of `steamos-manager` | These actions pull in Steam Deck BIOS and controller firmware, Renesas tools and the dock updater even with the hardware modules off |
| Turn off the `galileo-mura-extractor` wrapper | It runs as root, and only the screen of the Steam Deck OLED needs it |
| Limit how often the client and the compositor start, then open the maintenance screen | No candidate leaves a repeated failure |
| Let `logind` handle the power button, except while Gaming Mode runs | Jovian leaves the button to Steam, so it would do nothing on the maintenance screen |
| Remove the clean-up in `gamescope-session` | It deletes installed games without a question when less than 500 MB is free |
| Remove `-w 1280 -h 800` from the Gamescope command | It is the size of the Steam Deck screen |
| Replace `holo-update` in `jovian-stubs` | The console has no Nix profile, so it always asks for a restart. The replacement is the adapter below |

### Steam Deck firmware

`nix why-depends` traced `steamdeck-firmware` and `jupiter-dock-updater-bin` to SteamOS Manager. It still uses `jupiter-hw-support` to trim and format storage. The session keeps `holo-polkit-helpers`. The `jupiter-biosupdate` and `jupiter-dock-updater` scripts in `jovian-stubs` print messages and do not update hardware.

These are byte counts for ordinary BC-250 builds at `34ba2ce`, before and after removing the two actions. The closure sizes come from `nix path-info -S`. The other rows give file sizes. The Steam bootstrap digest stayed the same.

| Output | Before | After | Bytes saved |
| --- | ---: | ---: | ---: |
| Console closure | 6,916,677,880 | 6,833,174,584 | 83,503,296 |
| Installer closure | 9,931,300,216 | 9,815,753,912 | 115,546,304 |
| SquashFS store | 2,926,776,320 | 2,894,733,312 | 32,043,008 |
| Compressed disk | 2,960,192,556 | 2,928,523,351 | 31,669,205 |
| Compressed installer | 5,943,628,968 | 5,879,763,712 | 63,865,256 |

Both system slots still reserve 12 GiB each. The smaller downloads give no extra space for games.

With the same SteamOS Manager override, real Steam updated itself and reached sign-in under Gamescope in a disposable QEMU guest. The tester ran the Settings adapter as the player against a private feed. It reported `available 2`, printed progress, staged the signed update and returned `staged 2` with exit code 8 on the next check. Steam kept focus. This run did not test the signed-in Settings screen or a physical board.

## Updates from Steam Settings

Steam starts `/usr/bin/steamos-polkit-helpers/steamos-update`, a path inside its container. `nixos/modules/steamos-update.sh` is that command. It asks `gabe-stationd` for the same jobs as `gabectl`, so Steam cannot start a second updater. [service.md](service.md) explains the jobs.

| Request | Console | Exit code | Output |
| --- | --- | --- | --- |
| `--supports-duplicate-detection` | Any | 0 | None |
| `check`, or `--enable-duplicate-detection check` | A newer release exists | 0 | `available <version>` |
| | A release waits for a restart | 8 | `staged <version>` |
| | No newer release, no network, or a feed that the console refuses | 7 | None |
| No argument, or `--enable-duplicate-detection` | The release is installed, now or before | 0 | Lines such as `42%` |
| | No newer release | 7 | None |
| | The installation failed | 1 | Lines such as `42%` |

The requests are the five that [Bazzite documents](https://github.com/ublue-os/bazzite/blob/8fc60394780ae61d5c085ed53602d577599dceb7/system_files/deck/shared/usr/libexec/ogc/os-update). The results differ in three points. Each one comes from a run of the real client in QEMU on 28 December 2026:

- Bazzite answers a failed installation with 7. The client then records a success. With 1, it records a failure.
- Bazzite answers a check with 7 after an installation. A client that starts again then reports that the console is up to date. With 8, it still asks for the restart.
- Bazzite prints nothing for a check. The client takes the last word of the output as the version, and otherwise records `parse error`.

`gabectl status` shows which of `offline`, `refused`, `current`, `available`, `staged`, `rejected` and `failed` applies, because Steam cannot tell them all apart.

In the same run, the client installed a signed release through this command and followed its progress. It then recorded that a restart is necessary, and did not restart the console. Nobody has tested this after sign-in or on a BC-250.

## Use the fallback

Change to Steamix if Jovian no longer builds on the nixpkgs release that Gabe Station uses, or if the real client does not work without SDDM. Steamix needs the restart limit and an update command too.

## Tests that need the real client

### QEMU walkthrough

Follow [Gaming Mode in a window](development.md#gaming-mode-in-a-window) to start `just play` with a fresh disk. Keep the same state directory for every restart.

1. Choose a language and time zone. Check whether Steam needs any network settings. Let the client update itself and wait for sign-in.
2. Check that you hear sound and can use the keyboard and mouse. Sign in privately and open the library. Install and play a game that supports offline play and local saves.
3. Restart the guest. Check that Steam opens the library without asking you to sign in again. Under **Non-Steam**, look for exactly one **Gabe Station Control Centre** shortcut with artwork.
4. Launch the shortcut. Without clicking, use the arrow keys to select a menu and press <kbd>Enter</kbd> to open it. Press <kbd>Esc</kbd> twice, once to return to the main menu and once to close the Control Centre. Check that the arrow keys move the selection in Steam without a mouse click.
5. Make a local save in the game and quit. Choose **Go Offline** in Steam, restart the guest and load the same save.

In `just play` from [pull request #29](https://github.com/wimpysworld/gabe-station/pull/29), the tester heard sound and used the keyboard and mouse. The tester signed in, opened the library and installed and played a game. After a restart, Steam remembered the account without another sign-in. The tester found one shortcut with artwork, navigated the Control Centre and returned to a responsive Steam interface.

The tester reopened the same local save after **Go Offline** and a restart. Steam was in Offline Mode with the virtual network adapter still present. The tester did not record the client build or the game version.

### Separate QEMU checks

An earlier experiment used commit `ff408d6` with local guest overrides, NixOS `26.11.20261227.6aa7b2c`, Linux `6.18.71`, Gamescope `3.17.2` and QEMU `11.1.2`. Nobody signed in. The standard `just play` launcher accepts no extra QEMU arguments and supplies no gamepad.

- **Online setup:** QEMU supplied virtual Ethernet through network address translation. Steam needed no manual network settings and updated itself from build `1792618285` to `1797911173` before sign-in.
- **First start without a network:** With a fresh disk and no virtual network adapter (`-nic none`), Steam offered language and time zone selection, then showed **No networks found**.
- **Controller reconnection:** This check needs an instrumented guest. At sign-in, create a virtual Xbox 360 gamepad with `uinput` inside the guest. From the account name field, press Down on the D-pad. Remove the virtual device, recreate it and press Up. Down selected the password field and Up returned to the account name after reconnection. This check did not test controller focus in the Control Centre.

For each run, record the image revision, guest and client versions, QEMU, Gamescope, controller and game versions where available. Keep account details private. For a failure, record the starting state, steps, expected result and what happened instead.

### Controller focus in the Control Centre

In QEMU, the real Steam client stayed at sign-in. The tester launched `gabe-control` directly with `systemd-run --user`. To give the Control Centre focus, the tester manually set the X properties for the Gamescope base layer window and `STEAM_GAME`. This run did not test the library shortcut after sign-in.

- With a virtual Xbox 360 controller, the tester cancelled the first staging prompt and confirmed the second. The controller disconnected at 7% and reconnected at 37%. **Stage update** kept focus, the job ID stayed the same and the journal recorded one start of the staging unit.
- The tester cancelled the restart. Release 1 kept running with release 2 staged. In **Diagnostics**, the D-pad scrolled the report from line 1 to line 4. Pressing <kbd>B</kbd> twice returned focus to Steam automatically. The D-pad moved the selection on the sign-in screen.
- On the maintenance screen, opening the Control Centre needs a keyboard. Pressing <kbd>C</kbd> opened it in Gamescope without Steam. The tester used the controller to cancel a rollback and pressed <kbd>B</kbd> to return to maintenance.

### Checks on hardware

These checks still need a BC-250 or another computer with an AMD graphics processor:

- Does Gamescope start on the board without `--backend headless`, and do games use its Vulkan layer in 32-bit and 64-bit form?
- Does the power menu still show "Switch to Desktop", and does it have no effect?
- Does Steam Settings show the update, its progress and its failure to a player who has signed in?
- Launch the Control Centre from **Non-Steam**. Without clicking, use the D-pad and <kbd>A</kbd> to open a menu. Press <kbd>B</kbd> at the main menu. Does the D-pad move the selection in Steam again?
- Can the player set up Wi-Fi in the first start, when there is no network?
- Do controller pairing, sound over HDMI, variable refresh rate and HDR work?
