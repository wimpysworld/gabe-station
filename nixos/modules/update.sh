# Checks for a signed release, or stages it in the inactive slot.
# The result is one line in /run/gabe-station/state: a word, and a version where one applies.

runtime=/run/gabe-station

report() {
  echo "$*"
  echo "$*" > "$runtime/state.tmp"
  mv "$runtime/state.tmp" "$runtime/state"
}

sysupdate() { "$SYSUPDATE" --definitions=/etc/gabe-station/update/all "$@"; }

# Only one request can run at a time.
exec {lock}> "$runtime/lock"
flock "$lock"

disk="/dev/$(lsblk --noheadings --output PKNAME "$(findmnt --first-only --noheadings --output SOURCE /storage)")"
boot="$(lsblk --json --output PATH,PARTTYPENAME "$disk" | jq --raw-output '.blockdevices[] | select(.parttypename == "EFI System") | .path')"
ln --symbolic --force --no-dereference "$disk" "$runtime/disk"
mkdir --parents "$runtime/esp"
mount "$boot" "$runtime/esp"

if ! curl --silent --fail --max-time 30 --output /dev/null "$FEED/SHA256SUMS"; then
  report offline
  exit 1
fi

# The answer is empty when the updater does not trust the feed or cannot read it.
answer="$(sysupdate --json=short check-new)" || [ -n "$answer" ] || {
  report refused
  exit 1
}
candidate="$(jq --raw-output '.available // empty' <<< "$answer")"

if [ -z "$candidate" ]; then
  # The kernel is published last, so each kernel here belongs to a complete release.
  newest="$(printf '%s\n' "$runtime"/esp/EFI/Linux/"$IMAGE"_*.efi | sort --version-sort | tail --lines 1)"
  newest="${newest##*_}"
  newest="${newest%.efi}"
  if [ "$newest" = "$RUNNING" ]; then
    report current "$RUNNING"
  else
    report staged "$newest"
  fi
  exit
fi

if [ "$1" != stage ]; then
  report available "$candidate"
  exit
fi

report downloading "$candidate"
# Remove the other kernel first, so that no boot entry outlives its store.
# A failed update can leave partial data that only a vacuum clears.
if "$SYSUPDATE" --definitions=/etc/gabe-station/update/kernel --instances-max=1 vacuum &&
  { sysupdate update "$candidate" || { sysupdate vacuum && sysupdate update "$candidate"; }; }; then
  report staged "$candidate"
else
  report failed "$candidate"
  exit 1
fi
