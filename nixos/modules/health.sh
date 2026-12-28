# Passes when every probe passes, and then keeps passing for 30 seconds.
# systemd stops this script when that takes too long.

failed=
healthy() {
  local probe
  for probe in "$PROBES"/*; do
    "$probe" && continue
    # Report a probe once, not on every attempt.
    [ "$failed" = "$probe" ] || echo "waiting for the ${probe##*/} probe"
    failed="$probe"
    return 1
  done
}

until healthy; do sleep 1; done
for ((second = 0; second < 30; second++)); do
  sleep 1
  healthy || {
    echo "the ${failed##*/} probe passed, and then failed"
    exit 1
  }
done
echo "every probe passes"
