# Runs Gaming Mode, and opens the maintenance screen when it keeps failing.

maintenance() {
  local key
  while true; do
    clear
    cat << 'EOF'
Gabe Station could not start Steam.

Your games and saves are safe. Check that the console is online, then try again.

  Without a keyboard: press the power button to turn the console off, then turn it on again.
  With a keyboard:    press Enter to try again, N to set up the network,
                      or C to open the Control Centre.

EOF
    read -rsn 1 key
    clear
    case "$key" in
      c|C) PATH="/run/wrappers/bin:$PATH" gamescope -- /run/current-system/sw/bin/gabe-control || true ;;
      n|N) nmtui || true ;;
      *) return 0 ;;
    esac
  done
}

while true; do
  rm -f "$XDG_RUNTIME_DIR"/gabe-station-*
  while [ ! -e "$XDG_RUNTIME_DIR/gabe-station-failed" ] && gabe-station-attempt session; do
    systemd-inhibit --what=handle-power-key --who=Steam --why="Steam has its own power menu" \
      systemd-cat --identifier=gaming-mode start-gamescope-session || true
  done
  echo "Gaming Mode failed, so the maintenance screen opens" | systemd-cat --identifier=gaming-mode
  maintenance
done
