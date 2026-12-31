# Checks for a signed release, stages it in the inactive slot, or returns to the previous release.
# The result is one line in /run/gabe-station/state: a word, and a version where one applies.

# The metadata has its own signature. Never use its key or follow links from the index.
fetch_notes() (
  work="$(mktemp -d "$runtime/notes.XXXXXXXX")" || exit 1
  trap 'rm -rf "$work"' EXIT
  cd "$work" || exit 1
  for file in SHA256SUMS SHA256SUMS.gpg index.json; do
    curl --disable --silent --fail --globoff --max-time 5 --max-filesize 65536 \
      --output "$file" "$FEED/metadata/$file" || exit 1
  done
  gpg --no-options --homedir "$work" --batch --no-autostart --no-default-keyring \
    --keyring "$SYSTEMD_OPENPGP_KEYRING" --verify SHA256SUMS.gpg SHA256SUMS || exit 1
  grep --fixed-strings --line-regexp --quiet "$(sha256sum index.json)" SHA256SUMS || exit 1
  jq -ces --arg board "$BOARD" --arg channel "$CHANNEL" --arg version "$1" --arg pattern "$NOTES_PATTERN" '
    select(length == 1) | .[0] |
    select(.board == $board and .channel == $channel and .version == $version) |
    select(.releaseNotes | strings | test($pattern)) | {version, releaseNotes}
  ' index.json > notes.json || exit 1
  mv notes.json "$runtime/notes.json"
)

report() {
  case "$1" in
    available|staged) fetch_notes "$2" || true ;;
  esac
  echo "$*"
  echo "$*" > "$runtime/state.tmp"
  mv "$runtime/state.tmp" "$runtime/state"
}

kernel="$runtime/esp/EFI/Linux/$IMAGE"
sysupdate() { "$SYSUPDATE" --definitions=/etc/gabe-station/update/all "$@"; }

# Only one request can run at a time.
exec {lock}> "$runtime/lock"
flock "$lock"
if [ -n "${QUALIFICATION_FREE:-}" ]; then "$QUALIFICATION_FREE"; fi
rm -f "$runtime/notes.json" || true
finish() {
  save_releases
  # Something stopped the download.
  if grep --quiet '^downloading' "$runtime/state"; then report failed "$candidate"; fi
}
trap finish EXIT
trap 'exit 1' TERM

if [ "$1" = rollback ]; then
  # The boot loader does not choose a release that has no attempts left, unless there is no other.
  mapfile -t usable < <(printf '%s\n' "$kernel"_*.efi | grep --invert-match '+0[-.]' | sort --version-sort)
  if [ "${#usable[@]}" -lt 2 ]; then
    echo "there is no previous release"
    exit 1
  fi
  release="$(sed 's/.*_//; s/\.efi$//; s/+.*//' <<< "${usable[-1]}")"
  mv "${usable[-1]}" "${kernel}_$release+0-0.efi"
  sync --file-system "$runtime/esp"
  report rejected "$release"
  exit
fi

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
  if ls "${kernel}_$newest+0-0.efi" > /dev/null 2>&1; then
    report rejected "$newest"
  elif [ "$newest" = "$RUNNING" ]; then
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
