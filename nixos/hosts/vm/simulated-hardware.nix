# Hardware profiles and a hardware test that change nothing but files in /run.
{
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
      script = "[ ! -e /run/simulated-instability ]";
    };
  };
}
