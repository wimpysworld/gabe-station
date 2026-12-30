{
  config,
  pkgs,
  sensors,
}:
let
  inherit (config.boot.kernelPackages) kernel;
  drivers = config.systemd.tmpfiles.settings.graphics-driver;
  checkGraphics = packages: suffix: ''
    driver=${drivers."/run/opengl-driver${suffix}"."L+".argument}
    echo "Checking ${packages.stdenv.hostPlatform.system} graphics in $driver"
    radv=$(jq -er .ICD.library_path "$driver"/share/vulkan/icd.d/radeon_icd.*.json)
    wsi=$(jq -er .layer.library_path "$driver"/share/vulkan/implicit_layer.d/VkLayer_FROG_gamescope_wsi.*.json)
    test "$radv" -ef "$driver/lib/libvulkan_radeon.so"
    test "$wsi" -ef "$driver"/lib/libVkLayer_FROG_gamescope_wsi_*.so
    for library in \
      ${packages.vulkan-loader}/lib/libvulkan.so.1 \
      ${packages.libglvnd}/lib/libGL.so.1 \
      "$driver/lib/dri/radeonsi_dri.so" "$radv" "$wsi"; do
      ${packages.stdenv.cc.bintools.dynamicLinker} --list "$library" > /dev/null
    done
  '';
in
assert config.hardware.graphics.package.version == config.hardware.graphics.package32.version;
pkgs.runCommand "bc250-drivers"
  {
    nativeBuildInputs = [
      pkgs.jq
      pkgs.kmod
    ];
  }
  ''
    trap 'echo "BC-250 check failed: $BASH_COMMAND" >&2; exit 1' ERR
    ${checkGraphics pkgs ""}
    ${checkGraphics pkgs.pkgsi686Linux "-32"}

    grep -Fxq CONFIG_IA32_EMULATION=y ${kernel.configfile}
    grep -Fxq '# CONFIG_IA32_EMULATION_DEFAULT_DISABLED is not set' ${kernel.configfile}
    for file in cyan_skillfish2_{ce,me,mec,mec2,pfp,rlc,sdma,sdma1}.bin.zst; do
      test -s "${config.hardware.firmware}/lib/firmware/amdgpu/$file" || {
        echo "Missing AMDGPU firmware: $file" >&2
        exit 1
      }
    done

    release=${kernel.modDirVersion}
    modules=${config.system.modulesTree}
    magic=$(modinfo -b "$modules" -k "$release" -F vermagic amdgpu)
    echo "amdgpu: $magic"
    test "''${magic%% *}" = "$release"
    for sensor in ${toString sensors}; do
      ln -s "$sensor/lib/modules/$release/updates/"*.ko.xz .
    done
    for module in ntsync hid_nintendo hid_playstation ./nct6687.ko.xz ./bc250_vrm.ko.xz; do
      actual=$(modinfo -b "$modules" -k "$release" -F vermagic "$module")
      echo "$module: $actual"
      test "$actual" = "$magic"
    done
    touch "$out"
  ''
