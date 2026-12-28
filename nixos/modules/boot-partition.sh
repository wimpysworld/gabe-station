# Finds the disk of this console, and mounts its EFI partition for the calling service only.
# A second disk, such as the installer, can have partitions with the same labels.

runtime=/run/gabe-station
disk="/dev/$(lsblk --noheadings --output PKNAME "$(findmnt --first-only --noheadings --output SOURCE /storage)")"
boot="$(lsblk --json --output PATH,PARTTYPENAME "$disk" | jq --raw-output '.blockdevices[] | select(.parttypename == "EFI System") | .path')"
ln --symbolic --force --no-dereference "$disk" "$runtime/disk"
mkdir --parents "$runtime/esp"
mount "$boot" "$runtime/esp"

# Saves the names of the boot entries, oldest first, for gabe-stationd.
save_releases() {
  (cd "$runtime/esp/EFI/Linux" && printf '%s\n' *.efi) | sort --version-sort > "$runtime/releases.$$"
  mv "$runtime/releases.$$" "$runtime/releases"
}
