# Boots a Gabe Station disk image in QEMU, and keeps the disk and firmware state.
{
  writeShellApplication,
  coreutils,
  qemu_kvm,
  zstd,
  OVMF,
  image,
}:
writeShellApplication {
  name = "gabe-station-vm";
  runtimeInputs = [
    coreutils
    qemu_kvm
    zstd
  ];
  text = ''
    # Usage: gabe-station-vm [state directory [QEMU option]...]
    state="''${1:-.vm}"
    mkdir -p "$state"

    if [ ! -e "$state/disk.raw" ]; then
      zstd --decompress --force --sparse --quiet ${image} -o "$state/disk.raw.tmp"
      chmod 0644 "$state/disk.raw.tmp"
      mv "$state/disk.raw.tmp" "$state/disk.raw"
    fi
    if [ ! -e "$state/firmware.fd" ]; then
      install -m 0644 ${OVMF.fd}/FV/OVMF_VARS.fd "$state/firmware.fd"
    fi
    if [ ! -e "$state/board-uuid" ]; then
      cp /proc/sys/kernel/random/uuid "$state/board-uuid"
    fi

    exec qemu-system-x86_64 \
      -machine q35,accel=kvm \
      -uuid "$(< "$state/board-uuid")" \
      -fw_cfg "name=opt/gabe-run,string=$(< /proc/sys/kernel/random/uuid)" \
      -cpu host \
      -smp 2 \
      -m 2G \
      -display none \
      -monitor none \
      -chardev "stdio,id=console,mux=on,signal=off,logfile=$state/serial.log" \
      -serial chardev:console \
      -drive if=pflash,format=raw,readonly=on,file=${OVMF.fd}/FV/OVMF_CODE.fd \
      -drive "if=pflash,format=raw,file=$state/firmware.fd" \
      -drive "if=virtio,format=raw,file=$state/disk.raw" \
      "''${@:2}"
  '';
}
