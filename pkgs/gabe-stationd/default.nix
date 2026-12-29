# The service that owns the operations of the console, and its command-line client.
{ buildGoModule, lib }:
buildGoModule {
  pname = "gabe-stationd";
  version = "0";
  src = lib.fileset.toSource {
    root = ../..;
    fileset = lib.fileset.unions [
      ../../cmd
      ../../go.mod
      ../../go.sum
      ../../internal
    ];
  };
  vendorHash = "sha256-zwgwlT8zuK9cMq8bZDuWsRZ5edEfKjUD4fCTouNqH5E=";
  excludedPackages = [ "cmd/gabe-control" ];
  env.CGO_ENABLED = 0;
  postInstall = ''
    install -Dm0644 ${./dbus.conf} $out/share/dbus-1/system.d/world.wimpys.GabeStation1.conf
    install -Dm0644 ${./dbus.service} $out/share/dbus-1/system-services/world.wimpys.GabeStation1.service
    install -Dm0644 ${./polkit.policy} $out/share/polkit-1/actions/world.wimpys.gabestation.policy
  '';
  meta.license = lib.licenses.blueOak100;
}
