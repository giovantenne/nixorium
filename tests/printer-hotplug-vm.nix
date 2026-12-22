{ pkgs }:
# A USB printer event replayed while the system switches (a NixOS release
# change restarts udev) starts configure-printer@ for a printer that is
# already set up; the helper exits 1. The desktop module makes that exit no
# failure of the unit, so switch-to-configuration does not report a failed
# unit and stop a controller apply or a client update.
let
  inherit (pkgs) lib;
  # Called as a function, like the other focused tests: only the printer
  # setting under test is taken from the module.
  desktop = import ../modules/desktop.nix {
    isController = false;
    labSettings = {};
    labAssets = { backgrounds = []; };
    inherit lib pkgs;
  };
  unit = "configure-printer@usb-999-999.service";
in
pkgs.testers.runNixOSTest {
  name = "nixorium-printer-hotplug";
  nodes.machine = { ... }: {
    services.printing.enable = true;
    services.system-config-printer.enable = true;
    systemd.services."configure-printer@" = desktop.systemd.services."configure-printer@";
    system.stateVersion = "26.05";
  };
  testScript = ''
    machine.wait_for_unit("multi-user.target")

    with subtest("the helper exits 1 when it has nothing to set up"):
        machine.fail("${pkgs.system-config-printer}/etc/udev/udev-configure-printer add usb-999-999")

    with subtest("started by systemd, as udev starts it, that exit is no failure"):
        machine.succeed("systemctl reset-failed")
        machine.succeed("systemctl start ${unit}")
        machine.wait_until_succeeds("systemctl show -p ActiveState --value ${unit} | grep -Eqx 'inactive|failed'", timeout=60)
        machine.succeed("test \"$(systemctl show -p Result --value ${unit})\" = success")
        machine.succeed("test -z \"$(systemctl list-units --failed --plain --no-legend)\"")
  '';
}
