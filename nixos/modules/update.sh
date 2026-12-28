# Checks for a signed release, or stages it in the inactive slot.
# The result is one line in /run/gabe-station/state: a word, and a version where one applies.

report() {
  echo "$*"
  echo "$*" > "$runtime/state.tmp"
  mv "$runtime/state.tmp" "$runtime/state"
}

kernel="$runtime/esp/EFI/Linux/$IMAGE"
sysupdate() { "$SYSUPDATE" --definitions=/etc/gabe-station/update/all "$@"; }

# Only one request can run at a time.
exec {lock}> "$runtime/lock"
flock "$lock"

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
  # Its name can end with the attempts that are left, such as `+0-3`.
  newest="$(printf '%s\n' "$kernel"_*.efi | sed 's/.*_//; s/\.efi$//; s/+.*//' | sort --version-sort | tail --lines 1)"
  if [ "$newest" = "$RUNNING" ]; then
    report current "$RUNNING"
  elif ls "${kernel}_$newest+0-"* > /dev/null 2>&1; then
    report rejected "$newest"
  else
    report staged "$newest"
  fi
  exit
fi

if [ "$1" != stage ]; then
  report available "$candidate"
  exit
fi

# Until this release is confirmed, the other slot holds the only release that is known to work.
if ls "${kernel}_$RUNNING+"* > /dev/null 2>&1; then
  report unconfirmed "$RUNNING"
  exit 1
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
