# Gaming Mode session

**Decision:** Gabe Station uses the session of [Jovian](https://github.com/Jovian-Experiments/Jovian-NixOS), started by `greetd` instead of Jovian's own start-up. The fallback is [Steamix](https://github.com/arunoruto/steamix) with `greetd`. No host uses either yet.

Jovian packages the session scripts, the Gamescope and the `steamos-manager` that Valve ships, so the Steam client finds what it expects. Steamix writes its own version of that session, and began in August 2026. Both work without a desktop, but Jovian's own start-up does not.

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
| Turn off `enableAutoMountUdevRules`, `enableZram` and `enableDefaultCmdlineConfig` in `jovian.steamos` | They bring Steam Deck firmware tools, compressed swap that crashes some BC-250 boards, and kernel settings for Valve's hardware |
| Turn off the `galileo-mura-extractor` wrapper | It runs as root, and only the screen of the Steam Deck OLED needs it |
| Limit how often the client restarts, then open the maintenance screen | No candidate leaves a repeated failure |
| Remove the clean-up in `gamescope-session` | It deletes installed games without a question when less than 500 MB is free |
| Remove `-w 1280 -h 800` from the Gamescope command | It is the size of the Steam Deck screen |
| Replace `holo-update` in `jovian-stubs` | The console has no Nix profile. Gabe Station has its own updates |

## Use the fallback

Change to Steamix if Jovian no longer builds on the nixpkgs release that Gabe Station uses, or if the real client does not work without SDDM. Steamix needs the restart limit and an update command too.

## Tests that need the real client

A substitute client cannot answer these questions. They need a BC-250 or another computer with an AMD graphics processor:

- Does Gamescope start on the board without `--backend headless`, and do games use its Vulkan layer in 32-bit and 64-bit form?
- Does the power menu still show "Switch to Desktop", and does it have no effect?
- Which update command does the client start, and does Steam Settings show the result?
- Does the first start finish without a network, from the client that Jovian includes?
- Do Wi-Fi setup, controller pairing, sound over HDMI, variable refresh rate and HDR work?
