{ pkgs, labSettings, homeResetEphemeralPaths, workspaceSeed, workspaceWallpapers, nixoriumPackage, ... }:

{
  # Imported by home-reset.nix. Activation must not reset a live home: restoration waits for normal boot.
  environment.etc."nixorium-workspace-reset.json".text = builtins.toJSON {
    user = labSettings.studentUser;
    seed = workspaceSeed;
    ephemeralPaths = homeResetEphemeralPaths;
    wallpapers = workspaceWallpapers;
    btrfs = "${pkgs.btrfs-progs}/bin/btrfs";
    dconf = "${pkgs.dconf}/bin/dconf";
    systemctl = "${pkgs.systemd}/bin/systemctl";
    snapshots = labSettings.studentSnapshots or 5;
  };

  systemd.services.home-reset = {
    description = "Restore the configured student workspace before login";
    wantedBy = [ "multi-user.target" ];
    requiredBy = [ "systemd-user-sessions.service" "display-manager.service" ];
    # The reset refuses to run while any process uses the student account.
    # A web server the administrator adds as the student (httpd), and logrotate
    # switching to that account for its logs, must wait: a persistent daily logrotate run at boot otherwise
    # interrupts the reset and leaves recovery evidence that blocks login.
    before = [ "systemd-user-sessions.service" "display-manager.service" "httpd.service" "logrotate.service" ];
    after = [ "local-fs.target" "systemd-tmpfiles-setup.service" ];
    # A new profile takes effect at the next normal boot, not during switch.
    restartIfChanged = false;
    stopIfChanged = false;
    unitConfig = {
      "X-OnlyManualStart" = true;
      "X-StopOnRemoval" = false;
      RefuseManualStart = true;
      RequiresMountsFor = [ "/home/${labSettings.studentUser}" "/var/lib/home-snapshots" ];
    };
    serviceConfig = {
      Type = "oneshot";
      ExecStart = "${nixoriumPackage}/bin/nixorium-home-reset";
      RemainAfterExit = true;
      Restart = "no";
      TimeoutStartSec = "infinity";
      UMask = "0077";
      NoNewPrivileges = true;
      PrivateTmp = true;
      PrivateDevices = true;
      ProtectSystem = "strict";
      ProtectKernelTunables = true;
      ProtectKernelModules = true;
      ProtectControlGroups = true;
      RestrictAddressFamilies = [ "AF_UNIX" ];
      ReadWritePaths = [ "/home/${labSettings.studentUser}" "/var/lib/home-snapshots" ];
      # CAP_KILL stops programs a service started as the student before login.
      CapabilityBoundingSet = [ "CAP_CHOWN" "CAP_DAC_OVERRIDE" "CAP_FOWNER" "CAP_FSETID" "CAP_KILL" "CAP_SYS_ADMIN" ];
    };
  };
}
