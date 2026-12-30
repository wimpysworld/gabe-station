# Simulated board evidence and readings. The profile scripts never touch a board.
{ lib, pkgs, ... }:
let
  factory = lib.replicate 4 7;
  balanced = [
    31
    31
    31
    15
  ];
  # Each result records a separate simulated boot, not a live change to the mask.
  result = boot: mask: frameUs: {
    inherit boot mask frameUs;
    enumerated = mask;
    dispatched = mask;
    compute = 42;
    graphics = 255;
    memory = 1024;
    cpu = 309240004608;
    gpuC = 65;
    throttled = false;
    reset = false;
    hang = false;
  };
  isolated = group: bit: lib.imap0 (i: bits: if i == group then bits + bit else bits) factory;
  pairMasks =
    lib.concatMap
      (group: [
        (isolated group 8)
        (isolated group 16)
      ])
      [
        0
        1
        2
        3
      ];
  sensors = pkgs.writers.writeJSON "simulated-sensors.json" {
    board = "BC-250";
    firmware = "P3.00";
    modified = false;
    eightCoreFirmware = true;
    coreMask = 119; # 0x77
    physicalCores = 6;
    smuBytes = 116;
    afterUnlock = {
      coreMask = 255; # 0xff
      physicalCores = 8;
      smuBytes = 136;
    };
    core3Answer = 34360000512;
    core7Answer = 68720001024;
    combinedAnswer = 309240004608;
    graphics = {
      inherit factory;
      safe = result 1 factory 16000;
      pairs = lib.imap0 (i: mask: result (i + 2) mask 16000) pairMasks;
      balanced = result 10 balanced 14000;
      performance = result 11 (lib.replicate 4 31) 15000;
      trial = result 12 balanced 14000;
    };
    frequencyFix = "image";
    idleFix = "image";
    governor = "cyan";
    fanOwner = "firmware";
    fanRPM = 1800;
    cpuC = 50;
    gpuC = 56;
    cpuMHz = 3200;
    gpuMHz = 1500;
    utilisation = 40;
    powerW = 90;
    throttled = false;
  };
in
{
  boot.kernelModules = [ "qemu_fw_cfg" ];
  systemd.tmpfiles.rules = [ "C /run/simulated-sensors.json 0644 root root - ${sensors}" ];

  gabeStation.hardware = {
    profiles = {
      safe.script = "echo safe > /run/simulated-hardware";
      balanced = {
        description = "Simulated higher clock";
        script = "echo balanced > /run/simulated-hardware";
      };
    };
    tests.load = {
      description = "Simulated load";
      script = ''
        touch /run/simulated-load-active
        while [ -e /run/simulated-load-hold ]; do sleep 1; done
        [ ! -e /run/simulated-instability ]
      '';
    };
  };

  systemd.services.gabe-station-test-load.postStop = "rm -f /run/simulated-load-active";
}
