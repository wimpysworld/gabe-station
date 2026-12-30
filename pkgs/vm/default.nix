# Boots a Gabe Station disk image in QEMU, and keeps the disk and firmware state.
{
  lib,
  writeShellApplication,
  coreutils,
  qemu_kvm,
  util-linux,
  zstd,
  OVMF,
  image,
  interactive ? false,
}:
let
  mode = if interactive then "0600" else "0644";
in
writeShellApplication {
  name = if interactive then "gabe-station-play" else "gabe-station-vm";
  runtimeInputs = [
    coreutils
    qemu_kvm
    zstd
  ];
  text =
    (
      if interactive then
        ''
          if [ "$#" -ne 0 ]; then
            echo "gabe-station-play takes no arguments" >&2
            exit 1
          fi
          umask 077
          state="''${XDG_STATE_HOME:-$HOME/.local/state}/gabe-station/play"
          mkdir -p "$state"
          cd "$state"
          exec 9<.
          ${util-linux}/bin/flock --nonblock 9 || { echo "Cannot lock $state" >&2; exit 1; }
          prefix=play-
          if [ -n "''${WAYLAND_DISPLAY:-}" ]; then
            export SDL_VIDEODRIVER=wayland
          fi
        ''
      else
        ''
          # Usage: gabe-station-vm [state directory [QEMU option]...]
          state="''${1:-.vm}"
          mkdir -p "$state"
          prefix="$state/"
        ''
    )
    + ''
      disk="''${prefix}disk.raw"
      firmware="''${prefix}firmware.fd"
      board="''${prefix}board-uuid"
      if [ ! -e "$disk" ]; then
        zstd --decompress --force --sparse --quiet ${image} -o "$disk.tmp"
        chmod ${mode} "$disk.tmp"
        ${lib.optionalString interactive ''truncate -s 64G "$disk.tmp"''}
        mv "$disk.tmp" "$disk"
      fi
      if [ ! -e "$firmware" ]; then
        install -m ${mode} ${OVMF.fd}/FV/OVMF_VARS.fd "$firmware.tmp"
        mv "$firmware.tmp" "$firmware"
      fi
      if [ ! -e "$board" ]; then
        cp /proc/sys/kernel/random/uuid "$board.tmp"
        mv "$board.tmp" "$board"
      fi

      exec qemu-system-x86_64 \
        -machine q35,accel=kvm${lib.optionalString interactive ",memory-backend=mem,vmport=off"} \
        -uuid "$(< "$board")" \
        -fw_cfg "name=opt/gabe-run,string=$(< /proc/sys/kernel/random/uuid)" \
        -cpu host \
        -monitor none \
        -drive if=pflash,format=raw,readonly=on,file=${OVMF.fd}/FV/OVMF_CODE.fd \
        -drive "if=pflash,format=raw,file=$firmware" \
        -drive "if=virtio,format=raw,file=$disk" \
    ''
    + (
      if interactive then
        ''
          -smp 6 -m 8G \
          -object memory-backend-memfd,id=mem,size=8G,share=on \
          -serial none \
          -display sdl,gl=on \
          -vga none -device virtio-vga-gl,xres=1280,yres=720,hostmem=4G,blob=true,venus=true \
          -audiodev pipewire,id=audio -device ich9-intel-hda -device hda-output,audiodev=audio \
          -nic user,model=virtio-net-pci
        ''
      else
        ''
          -smp 2 \
          -m 2G \
          -display none \
          -chardev "stdio,id=console,mux=on,signal=off,logfile=$state/serial.log" \
          -serial chardev:console \
          "''${@:2}"
        ''
    );
}
