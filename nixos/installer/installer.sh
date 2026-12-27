# Installs or repairs Gabe Station from this media. The Nix module supplies the variables.

# The disk that this system runs from is never a target.
source_disk="$(lsblk --noheadings --output PKNAME "$(findmnt --first-only --noheadings --output SOURCE /nix/store)")"
[ -n "$source_disk" ]

# disks <any or installed>: prints the path of each possible target.
disks() {
  lsblk --json --bytes --output NAME,PATH,TYPE,RO,SIZE,PARTTYPE | jq --raw-output \
    --arg source "$source_disk" --arg storage "$STORAGE_TYPE" --arg want "$1" \
    '.blockdevices[]
      | select(.type == "disk" and (.ro | not) and .size > 0 and .name != $source)
      | select($want == "any" or any(.children[]?; .parttype == $storage))
      | .path'
}

describe() {
  lsblk --json --bytes --nodeps --output PATH,MODEL,SERIAL,SIZE "$1" | jq --raw-output \
    '.blockdevices[] | "\(.model // "Unknown model"), \(.size / 1e9 | floor) GB, serial \(.serial // "unknown") (\(.path))"'
}

# Prints a number that the kernel never uses again, even for a disk that looks the same.
sequence() { lsblk --noheadings --nodeps --output DISK-SEQ "$1"; }

# choose <any or installed> <message when there is no such disk>
# Sets `disk` to the choice of the user, `name` to its description and `attached` to its sequence.
choose() {
  local paths path number names=() sequences=()
  mapfile -t paths < <(disks "$1")
  if [ ${#paths[@]} -eq 0 ]; then
    echo "$2"
    return 1
  fi
  echo
  number=0
  for path in "${paths[@]}"; do
    number=$((number + 1))
    sequences+=("$(sequence "$path")")
    names+=("$(describe "$path")")
    echo "  $number) ${names[-1]}"
  done
  read -rp "Disk number, or Enter to cancel: " number
  if ! [[ "$number" =~ ^[1-9][0-9]?$ ]] || [ "$number" -gt ${#paths[@]} ]; then
    cancelled
    return 1
  fi
  disk="${paths[number - 1]}"
  name="${names[number - 1]}"
  attached="${sequences[number - 1]}"
}

cancelled() { echo "Cancelled. No disk was changed."; }

verify() {
  echo "Checking the release on this media..."
  if ! sha256sum --check --quiet "$CHECKSUMS"; then
    echo "This media is damaged. No disk was changed. Write the media again."
    return 1
  fi
}

# write <word to type> <warning> <systemd-repart options>
write() {
  local word="$1" warning="$2" answer
  shift 2
  if ! systemd-repart --dry-run=yes --definitions="$LAYOUT" "$@" "$disk" > /dev/null; then
    echo "Gabe Station does not fit on $name. No disk was changed."
    return 1
  fi
  echo
  echo "$name"
  echo "$warning"
  read -rp "Type $word to continue: " answer
  # Another disk can take the same path while a question is open.
  if [ "$answer" != "$word" ] || [ -z "$attached" ] || [ "$(sequence "$disk")" != "$attached" ]; then
    cancelled
    return 1
  fi
  echo "Writing. Do not turn off the power..."
  if ! systemd-repart --dry-run=no --seed=random --definitions="$LAYOUT" "$@" "$disk" > /dev/null; then
    echo "The write failed. $name is not ready to use."
    return 1
  fi
}

finish() {
  read -rp "$1 Remove this media, then press Enter to restart. "
  systemctl reboot
  sleep infinity
}

install_release() {
  verify &&
    choose any "There is no disk to install on." &&
    write ERASE "This erases everything on this disk, including games and saves." --empty=force &&
    finish "Gabe Station $VERSION is installed."
}

repair_release() {
  verify &&
    choose installed "There is no Gabe Station disk to repair." &&
    write REPAIR "This replaces the system on this disk with release $VERSION. Games, saves and settings stay." \
      --empty=refuse --factory-reset=yes &&
    finish "Gabe Station $VERSION is repaired."
}

while true; do
  echo
  echo "Gabe Station $VERSION"
  echo "  1) Install, and erase a disk"
  echo "  2) Repair, and keep games and saves"
  echo "  3) Power off"
  read -rp "Choice: " choice
  case "$choice" in
    1) install_release || true ;;
    2) repair_release || true ;;
    3)
      systemctl poweroff
      sleep infinity
      ;;
  esac
done
