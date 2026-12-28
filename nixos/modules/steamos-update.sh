# Answers the update requests of Steam. docs/gaming-mode.md explains the requests and the results.

done=0
failed=1
none=7
restart=8

check=
for argument in "$@"; do
  case "$argument" in
    --supports-duplicate-detection) exit "$done" ;;
    check) check=1 ;;
  esac
done

if [ -n "$check" ]; then
  # Steam shows the last word as the version.
  result="$(gabectl check 2> /dev/null)" || exit "$none"
  case "$result" in
    available*) echo "$result" ;;
    staged*)
      echo "$result"
      exit "$restart"
      ;;
    *) exit "$none" ;;
  esac
  exit "$done"
fi

# Steam reads lines such as `42%`. The job continues when Steam stops, and a repeat follows it.
exec {steam}>&1
result="$(gabectl stage 2> /dev/null | while read -r line; do
  if [[ "$line" == *% ]]; then echo "$line" >&"$steam"; else echo "$line"; fi
done)" || exit "$failed"
[[ "$result" == staged* ]] || exit "$none"
