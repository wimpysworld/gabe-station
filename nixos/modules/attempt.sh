# attempt <part>: counts the starts of a part of the session. It allows five in 15 minutes.
starts="$XDG_RUNTIME_DIR/gabe-station-$1"
now="$(date +%s)"
echo "$now" >> "$starts"
if (($(tail -n 6 "$starts" | wc -l) < 6 || now - $(tail -n 6 "$starts" | head -n 1) > 900)); then
  exit 0
fi

echo "the $1 started five times in 15 minutes"
touch "$XDG_RUNTIME_DIR/gabe-station-failed"
systemctl --user stop --no-block gamescope-session.target
exit 1
