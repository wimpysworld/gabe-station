{
  lib,
  procps,
  python3,
  writeShellApplication,
}:
let
  python = python3.withPackages (packages: [ packages.vdf ]);
in
writeShellApplication {
  name = "gabe-shortcut";
  runtimeInputs = [ procps ];
  text = ''
    # Steam does not have to honour an advisory lock on shortcuts.vdf.
    status=0
    pgrep --uid "$UID" --exact 'steam|steamwebhelper' >/dev/null || status=$?
    if (( status != 1 )); then exit 0; fi

    exec ${lib.getExe python} -I ${./shortcut.py} \
      ${./portrait.png} ${./landscape.png} ${../../cmd/gabe-control/icon.png}
  '';
  derivationArgs.postCheck = ''
    ${lib.getExe python} -I ${./test.py} "$target"
  '';
}
