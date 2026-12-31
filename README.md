<!-- tailor:social-header:start -->
<p align="center">
  <a href="https://github.com/wimpysworld/gabe-station"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/hero-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/hero-light.svg" alt="Gabe Station"></picture></a>
</p>
<!-- tailor:social-header:end -->

<!-- tailor:social-links:start -->
<p align="center">
  <a href="https://bsky.app/profile/wimpys.world"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/link-bluesky-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/link-bluesky-light.svg" alt="Bluesky"></picture></a>
  <a href="https://wimpysworld.social/@martin"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/link-mastodon-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/link-mastodon-light.svg" alt="Mastodon"></picture></a>
  <a href="https://linkedin.com/in/martinwimpress"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/link-linkedin-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/link-linkedin-light.svg" alt="LinkedIn"></picture></a>
</p>
<!-- tailor:social-links:end -->

<!-- tailor:social-community:start -->
<p align="center">
  <a href="https://discord.com/invite/vUsydfP"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/community-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/community-light.svg" alt="Discord community"></picture></a>
</p>
<!-- tailor:social-community:end -->

Gabe Station turns an AMD BC-250, a former mining board with Zen 2 processor cores and RDNA 2 graphics, into a games console for the living room. Turn it on, and Steam starts. There is no desktop to look after, and an update that fails does not leave you with a console that cannot start.

> [!WARNING]
> Gabe Station is in early development. The image builds with the board drivers, but Gabe Station has run only in a virtual machine, never on a BC-250. There is no release to download. Do not install it on a real disk yet.

## Features

- **Straight into Steam:** the console starts Steam in Gaming Mode, without a desktop or a password.
- **Two releases on the disk:** an update goes beside the running release, so you can play while it downloads.
- **Automatic way back:** a new release has three attempts to start and pass its checks. If all three fail, the previous release starts again.
- **Signed updates:** the console installs only a release that has a signature from a trusted key.
- **Release notes:** compare the installed release with an offered or staged update in the Control Centre. Installed notes work offline.
- **Your games stay:** updates, rollbacks and repairs keep your games, saves and settings.
- **Control Centre:** open it from your Steam library or press <kbd>C</kbd> on the maintenance screen if Steam cannot start.
- **Updates and diagnostics:** update from Steam Settings, or use `gabectl` for updates, rollbacks and fault reports.
- **Built from source with NixOS:** one flake describes the whole image, and tests start it in a virtual machine for each change.

There is no public update feed. Ordinary builds have updates turned off. Developers can [rehearse signed updates on a private mirror](docs/updates.md#rehearse-a-private-release).

<!-- tailor:social-stats:start -->
<p align="center">
  <a href="https://github.com/wimpysworld/gabe-station/pulse"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/stats-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/stats-light.svg" alt="Gabe Station statistics"></picture></a>
</p>
<!-- tailor:social-stats:end -->

## Get started

The [wiki](https://github.com/wimpysworld/gabe-station/wiki) has the guides for players:

| Guide | Read it to |
| --- | --- |
| [Install and repair](https://github.com/wimpysworld/gabe-station/wiki/Install-and-repair) | Make the USB drive, install the system, or repair it and keep your games |
| [Gaming Mode](https://github.com/wimpysworld/gabe-station/wiki/Gaming-Mode) | Learn what happens at power on, and what to do when Steam does not start |
| [Updates and recovery](https://github.com/wimpysworld/gabe-station/wiki/Updates-and-recovery) | Install a release, understand its trial, and go back to the previous one |
| [Control with gabectl](https://github.com/wimpysworld/gabe-station/wiki/Control-with-gabectl) | Check, update and diagnose the console from a shell |

To try Gaming Mode without a BC-250, run `just play`. It starts Steam and Gamescope in a QEMU window. For a serial console with substitutes for both, run `nix run .#vm`. The two machines keep separate disks. See [Development](docs/development.md#run-the-virtual-machine) for the host requirements and how to shut down.

Only the virtual machines can [test simulated graphics, eight CPU cores and memory](docs/service.md#hardware) across a restart. If the test fails with eight cores active, stop QEMU. A restart cannot restore six cores.

<!-- tailor:social-sponsors:start -->
<p align="center">
  <a href="https://github.com/sponsors/flexiondotorg"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/sponsors-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/sponsors-light.svg" alt="Gabe Station sponsors"></picture></a>
</p>
<!-- tailor:social-sponsors:end -->

## Develop

| Document | Content |
| --- | --- |
| [Development](docs/development.md) | Build the image or the standalone Control Centre (`gabe-control`), run the checks and inspect the disk layout |
| [Gaming Mode session](docs/gaming-mode.md) | How the console starts Steam, and what happens when Steam fails |
| [Operations service](docs/service.md) | `gabe-stationd`, its D-Bus interface, and who can use it |
| [Updates](docs/updates.md) | The trust rules, the order of the writes, and the trial of a new release |

Read [Contributing](CONTRIBUTING.md) before you send a change, and [Support](SUPPORT.md) when you need help. The pages of the wiki are in `wiki/`, and a merge to `main` publishes them.

## Licence

[Blue Oak Model License 1.0.0](LICENSE) covers the project code. It does not grant permission to redistribute the images. The `bc250` and `play` images include the Steam client. See [what blocks redistribution](docs/updates.md#what-blocks-redistribution).

Gabe Station is an independent project. It has no connection with Valve, Sony or AMD, and their names and trademarks belong to them.

<!-- tailor:social-stars:start -->
<p align="center">
  <a href="https://github.com/wimpysworld/gabe-station"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/stars-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/stars-light.svg" alt="Gabe Station star history"></picture></a>
</p>
<!-- tailor:social-stars:end -->

<!-- tailor:social-contributors:start -->
<p align="center">
  <a href="https://github.com/wimpysworld/gabe-station/graphs/contributors"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/contributors-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/contributors-light.svg" alt="Gabe Station contributors"></picture></a>
</p>
<!-- tailor:social-contributors:end -->

<!-- tailor:social-footer:start -->
<p align="center">
  <a href="https://tailor.wimpys.world"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/footer-dark.svg"><img src="https://raw.githubusercontent.com/wimpysworld/gabe-station/social-assets/footer-light.svg" alt="Fitted by Tailor"></picture></a>
</p>
<!-- tailor:social-footer:end -->
