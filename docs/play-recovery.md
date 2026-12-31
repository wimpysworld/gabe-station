# Rehearse Steam recovery in QEMU

Use a fresh `play` image to recover from a failed Steam start, install a signed update and roll back offline. Check the same save after each recovery. This runs the real Steam client, Gamescope and Control Centre in QEMU, not the substitutes in the automated checks or a BC-250.

Use the [Gaming Mode host requirements](development.md#gaming-mode-in-a-window). Start a fresh Bash shell at the root of a clean checkout and keep it open throughout. Allow space for two sparse 64 GiB disks, the builds and a copy of the update. Do not use your usual `just play` files, a physical drive or an existing signing key.

## Build two private releases

Create a private directory outside the checkout. Use the tools from the locked nixpkgs and export only the disposable public key to Nix.

```bash
set -euo pipefail
umask 077
work=$(mktemp -d "$HOME/gabe-play.XXXXXXXX")
echo "$work"
nix build --impure --out-link "$work/tools" --expr '
  with (builtins.getFlake (toString ./.)).inputs.nixpkgs.legacyPackages.x86_64-linux;
  linkFarm "play-tools" {
    inherit coreutils diffutils e2fsprogs gnupg jq netcat python3 qemu_kvm util-linux zstd;
    firmware = OVMF.fd;
  }'
for tool in "$work"/tools/*; do PATH="$tool/bin:$PATH"; done

mkdir -m 700 "$work/signing"
gpg --no-options --homedir "$work/signing" --batch --passphrase '' \
  --quick-generate-key 'Gabe Station disposable VM' ed25519 sign 1d
gpg --no-options --homedir "$work/signing" --batch --export > "$work/public.gpg"
test -s "$work/public.gpg"
```

Ordinary images have updates off. Extend `play` for both releases so that they trust the same key and use the same private feed. The [update filenames](updates.md#trust) use the board name `vm` even with the real client.

```bash
PUBLIC_KEY="$work/public.gpg" nix build --impure --max-jobs 1 --out-link "$work/build" --expr '
  let
    play = (builtins.getFlake (toString ./.)).nixosConfigurations.play;
    build = version: (play.extendModules {
      modules = [{
        system.image.version = version;
        gabeStation.update = {
          enable = true;
          channel = "development";
          url = "http://10.0.2.100:8000";
          keyring = builtins.path {
            path = builtins.toPath (builtins.getEnv "PUBLIC_KEY");
            name = "play-public.gpg";
          };
        };
      }];
    }).config.system.build;
  in [ (build "1").image (build "2").release ]'

python3 -B - "$work" <<'PY'
from pathlib import Path
import sys
from release.stage import write_feed

w = Path(sys.argv[1])
write_feed(w / "build-1", w / "feed", "vm", "development", "2", w / "signing")
PY
(
  cd "$work/feed"
  gpgv --keyring "$work/public.gpg" SHA256SUMS.gpg SHA256SUMS
  sha256sum --check SHA256SUMS
)
```

Require a good signature and `OK` for both files. Keep the builds and feed private.

## Prepare the baseline

Use the [interactive runner's](../pkgs/vm/default.nix) devices with a terminal monitor and no automatic reboot. Each restart exits QEMU so that you can change the stopped disk before the next boot.

```bash
firmware="$work/tools/firmware/FV"
mkdir "$work/base"
zstd --decompress --sparse --quiet "$work"/build/*.raw.zst -o "$work/base/play-disk.raw"
chmod 0600 "$work/base/play-disk.raw"
truncate -s 64G "$work/base/play-disk.raw"
install -m 600 "$firmware/OVMF_VARS.fd" "$work/base/play-firmware.fd"
cp /proc/sys/kernel/random/uuid "$work/base/play-board-uuid"

if [[ -n ${WAYLAND_DISPLAY:-} ]]; then export SDL_VIDEODRIVER=wayland; fi
play_vm() (
  cd "$work/$state"
  exec 9<.
  flock -n 9
  exec qemu-system-x86_64 \
    -machine q35,accel=kvm,memory-backend=mem,vmport=off \
    -uuid "$(<play-board-uuid)" -fw_cfg "name=opt/gabe-run,string=$(</proc/sys/kernel/random/uuid)" \
    -cpu host -monitor stdio -no-reboot \
    -drive "if=pflash,format=raw,readonly=on,file=$firmware/OVMF_CODE.fd" \
    -drive if=pflash,format=raw,file=play-firmware.fd \
    -drive if=virtio,format=raw,file=play-disk.raw \
    -smp 6 -m 8G -object memory-backend-memfd,id=mem,size=8G,share=on \
    -serial none -display sdl,gl=on -vga none \
    -device virtio-vga-gl,xres=1280,yres=720,hostmem=4G,blob=true,venus=true \
    -audiodev pipewire,id=audio -device ich9-intel-hda -device hda-output,audiodev=audio \
    -nic "${1:-none}"
)
state=base
play_vm
```

Wait for Steam's language list. This is the offline setup screen, not sign-in. Do not enter credentials.

To stop from Steam, release the keyboard with <kbd>Ctrl</kbd>+<kbd>Alt</kbd>+<kbd>G</kbd>. At the terminal's `(qemu)` prompt, enter `sendkey ctrl-alt-f2`. Wait for the guest's text login prompt, then enter `sendkey ctrl-alt-delete` at `(qemu)`. Wait for Bash to return. Do not close the window or type these commands into the guest.

**Only edit a stopped disposable disk.** Locate the ext4 partition by name. Its offset is the first sector times 512 bytes. Write a sample save as the player, then copy the disk, firmware and board identity together.

```bash
storage() (
  cd "$work/$state"
  test -f play-disk.raw && test ! -L play-disk.raw || exit 1
  start=$(sfdisk --json play-disk.raw | jq -e '.partitiontable.partitions[] | select(.name == "storage") | .start')
  test "$start" -gt 0
  flock -n . debugfs "$@" "play-disk.raw?offset=$((start * 512))"
)
check_save() {
  storage -R 'cat /home/player/save' > "$work/readback"
  cmp "$work/save" "$work/readback"
  sha256sum "$work/readback"
}
printf 'Gabe Station rehearsal\nslot=4\ncheckpoint=jetty\n' > "$work/save"
storage -w -R 'write ../save /home/player/save'
storage -w -R 'set_inode_field /home/player/save uid 1000'
storage -w -R 'set_inode_field /home/player/save gid 100'
storage -R 'stat /home/player/save'
check_save

mkdir "$work/trial"
cp --sparse=always "$work"/base/play-{disk.raw,firmware.fd,board-uuid} "$work/trial/"
state=trial
```

Require user 1000 and group 100. Each `check_save` must give no difference from `cmp` and print `7aaef9435b420a5e2eb67b3d4c31964124cfe9617513b224ff07d45e0ef4392b`. Leave `base` untouched from now on.

## Recover Steam offline

Deny the player access to Steam's directory on the copy. The leading `04` preserves the directory type. Check that the original mode is `0700`, then expect `0000` after the change.

```bash
steam=/home/player/.local/share/Steam
steam_mode() {
  storage -w -R "set_inode_field $steam mode $1"
  storage -R "stat $steam"
}
storage -R "stat $steam"
steam_mode 040000
play_vm
```

1. After five failed starts, expect "Gabe Station could not start Steam." Press <kbd>C</kbd> to open the Control Centre without Steam.
2. Check **Overview** shows **Running now** 1. Use the arrow keys and <kbd>Enter</kbd> to choose **Updates** then **Check for updates**. Expect "Update server unreachable".
3. Choose **Restart console** then **Confirm**. Wait for QEMU to exit.

Restore access and start offline:

```bash
steam_mode 040700
play_vm
```

Check that Steam returns to the language list. Stop from Steam with the two monitor commands above.

## Stage release 2

Check the save, repeat the fault and print the server command:

```bash
check_save
steam_mode 040000
printf '%q -m http.server 8000 --bind 127.0.0.1 --directory %q\n' \
  "$work/tools/python3/bin/python3" "$work/feed"
```

Run the printed command in a second terminal. Wait for the server to listen on `127.0.0.1:8000`. Serve only `feed`, never the signing directory or its parent. In the original shell, allow only the forwarded connection to this server:

```bash
play_vm 'user,model=virtio-net-pci,restrict=on,guestfwd=tcp:10.0.2.100:8000-cmd:nc 127.0.0.1 8000'
```

1. At maintenance, press <kbd>C</kbd>. Choose **Updates** then **Check for updates**. Expect "Release 2 available".
2. Choose **Stage update** then **Confirm**. Wait for "Release 2 staged".
3. Stop the server with <kbd>Ctrl</kbd>+<kbd>C</kbd> in the second terminal. Choose **Restart console** then **Confirm** in the guest. Wait for QEMU to exit.

Restore access **before** the first start of release 2. Maintenance cannot pass the [trial](updates.md#trial-of-a-new-release). This and all remaining boots have no network adapter.

```bash
steam_mode 040700
play_vm
```

Leave Steam at the language list for 90 seconds. Stop with the monitor commands. Check the save and return to maintenance:

```bash
check_save
steam_mode 040000
play_vm
```

## Roll back offline

1. Press <kbd>C</kbd>. On **Overview**, require **Running now** 2, **Release status** Confirmed and **Previous release** 1.
2. Choose **Recovery**, **Schedule rollback** and **Confirm**. Return to **Overview**. Require **Running now** 2, **Next start** 1 and "Release 2 rejected".
3. Choose **Updates**, **Restart console** and **Confirm**. Wait for QEMU to exit.

```bash
steam_mode 040700
play_vm
```

Check that the arrow keys move the selection in Steam setup. Stop with the monitor commands. Verify the running release separately, because the language list does not identify it:

```bash
check_save
steam_mode 040000
play_vm
```

Press <kbd>C</kbd>. Require **Running now** 1, **Next start** 1 and **Release status** Confirmed. Choose **Updates**, **Restart console** and **Confirm**. When QEMU exits, restore permissions and compare both disks with the original save:

```bash
steam_mode 040700
check_save
(state=base; check_save)
```

Keep the results you need, then discard the private directory printed at the start, including the disposable signing key.
