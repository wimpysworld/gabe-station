# Only the split is simulated. Each comparison uses the same real swap file.
{ lib, pkgs, ... }:
let
  file = "/storage/system/swap/memory";
  zswap = "/sys/module/zswap/parameters/enabled";
  active = ''grep -q "^${file}[[:space:]]" /proc/swaps'';
  # The marker distinguishes an interrupted allocation from an unrelated file.
  cleanPartial = ''
    for temporary in ${file}.partial-*; do
      if [ -f "$temporary" ] && [ ! -L "$temporary" ] &&
         [ "$(getfattr --only-values -n user.gabe-memory "$temporary")" = swap ]; then
        rm "$temporary"
      fi
    done
  '';
  splits = {
    memory-512-dynamic = 512;
    memory-4 = 4096;
    memory-6 = 6144;
    memory-8 = 8192;
  };
in
{
  boot.kernelParams = [ "zswap.enabled=0" ];
  gabeStation.hardware.tests = lib.mapAttrs (_: mib: {
    description = "Simulate ${toString mib} MiB${
      lib.optionalString (mib == 512) " dynamic"
    } with 16 GiB of disk swap";
    script = ''
      size=$((16 * 1024 * 1024 * 1024))
      file=${file}
      if [ ! -e "$file" ] && [ ! -L "$file" ]; then
        ${cleanPartial}
        available=$(stat -f -c '%a * %S' /storage)
        if (( available < size )); then
          echo "The memory comparison needs 16 GiB free on /storage" >&2
          exit 1
        fi

        # Publish only a complete file. Never format an existing file.
        temporary=$(mktemp "$file.partial-XXXXXXXX")
        setfattr -n user.gabe-memory -v swap "$temporary"
        fallocate --length "$size" "$temporary"
        mkswap --label gabe-memory "$temporary"
        sync "$temporary"
        mv -nT "$temporary" "$file"
      fi

      [ -f "$file" ] && [ ! -L "$file" ] || exit 1
      [ "$(stat -c '%u:%g:%a:%h:%s' "$file")" = "0:0:600:1:$size" ]
      [ "$(blkid -p -n swap -s LABEL -o value "$file")" = gabe-memory ]
      echo 1 > ${zswap}
      [ "$(< ${zswap})" = Y ]
      ${active} || swapon "$file"
      ${active}
      echo ${toString mib} > /run/simulated-memory.new
      mv -T /run/simulated-memory.new /run/simulated-memory
    '';
  }) splits;

  gabeStation.experiments = [ "gabe-station-memory-reset" ];
  systemd.services = {
    gabe-station-memory-reset = {
      description = "Clear the simulated memory split and stop comparison swap";
      path = [ pkgs.util-linux ];
      unitConfig.StartLimitIntervalSec = 0;
      serviceConfig.Type = "oneshot";
      script = ''
        echo 0 > ${zswap}
        if ${active}; then swapoff ${file}; fi
        rm -f /run/simulated-memory /run/simulated-memory.new
      '';
    };
  }
  // lib.mapAttrs' (name: _: {
    name = "gabe-station-test-${name}";
    value = {
      path = [
        pkgs.attr
        pkgs.util-linux
      ];
      # systemd also runs this when the monitor kills the comparison.
      postStop = ''
        if [ "$SERVICE_RESULT" != success ] || [ "$EXIT_CODE" != exited ]; then
          systemctl start gabe-station-memory-reset.service
          ${cleanPartial}
        fi
      '';
    };
  }) splits;
}
