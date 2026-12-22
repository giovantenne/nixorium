{ system ? builtins.currentSystem }:
let
  lock = builtins.fromJSON (builtins.readFile ../flake.lock);
  nixpkgsNode = lock.nodes.${lock.nodes.${lock.root}.inputs.nixpkgs};
  nixpkgs = builtins.fetchTree nixpkgsNode.locked;
  pkgs = import nixpkgs.outPath {
    inherit system;
  };
  configSchemaTest = import ./eval-lab-config.nix {
    inherit (pkgs) lib;
  };
  settingsSchemaTest = import ./eval-lab-settings.nix {
    inherit (pkgs) lib;
  };
  softwareSchemaTest = import ./eval-lab-software.nix {
    inherit (pkgs) lib;
    inherit pkgs;
  };
  softwarePresetSchemaTest = import ./eval-software-presets.nix {
    inherit (pkgs) lib;
  };
  workspaceSchemaTest = import ./eval-workspace-profile.nix {
    inherit (pkgs) lib;
  };
  homeFilesSchemaTest = import ./eval-home-files.nix { inherit (pkgs) lib; };
  workspaceResolutionTest = import ./resolve-workspace-profile.nix {
    inherit (pkgs) lib;
    realPkgs = import nixpkgs.outPath { inherit system; config.allowUnfree = true; };
  };
  nixoriumPackage = pkgs.callPackage ../pkgs/nixorium.nix {};
  documentationGenerator = nixoriumPackage.overrideAttrs (_: {
    pname = "nixorium-docs";
    subPackages = [ "cmd/nixorium-docs" ];
    doCheck = false;
    ldflags = [];
    postFixup = "";
  });
  documentationSource = pkgs.lib.fileset.toSource {
    root = ../.;
    fileset = pkgs.lib.fileset.unions [ ../docs/tui-gallery.md ../docs/menu-map.md ];
  };
in
{
  shell-regression-fixtures = pkgs.runCommand "nixorium-shell-regression-fixtures" {
    outputs = [ "out" "second" ];
  } ''
    mkdir "$out" "$second"
  '';
  config-schema = assert configSchemaTest; pkgs.runCommand "nixorium-config-schema-test" {} ''
    touch "$out"
  '';
  settings-schema = assert settingsSchemaTest; pkgs.runCommand "nixorium-settings-schema-test" {} ''
    touch "$out"
  '';
  software-schema = assert softwareSchemaTest; pkgs.runCommand "nixorium-software-schema-test" {} ''
    touch "$out"
  '';
  software-preset-schema = assert softwarePresetSchemaTest; pkgs.runCommand "nixorium-software-preset-schema-test" {} ''
    touch "$out"
  '';
  desktop-profile = import ./desktop-profile.nix { inherit pkgs; };
  workspace-seed = import ./workspace-seed.nix { inherit pkgs; };
  workspace-seed-pinned = import ./workspace-seed.nix { inherit pkgs; usePinnedExtension = true; };
  home-reset-filesystem-vm = import ./home-reset-filesystem-vm.nix { inherit pkgs; };
  workspace-reset-service-vm = import ./workspace-reset-service-vm.nix { inherit pkgs; };
  workspace-reset-service-tcg = import ./workspace-reset-service-vm.nix { inherit pkgs; useKVM = false; };
  workspace-editor-vm = import ./workspace-reset-service-vm.nix { inherit pkgs; editorQualification = true; };
  programming-profile-vm = import ./programming-profile-vm.nix { inherit pkgs; };
  session-state-vm = import ./session-state-vm.nix { inherit pkgs; };
  stay-active-vm = import ./stay-active-vm.nix { inherit pkgs; };
  staff-home-writes-vm = import ./staff-home-writes-vm.nix { inherit pkgs; };
  printer-hotplug-vm = import ./printer-hotplug-vm.nix { inherit pkgs; };
  classroom-view-vm = import ./classroom-view-vm.nix { inherit pkgs; };
  telemetry-vm = import ./telemetry-vm.nix { inherit pkgs; };
  clean-generations-vm = import ./clean-generations-vm.nix { inherit pkgs; };
  workspace-schema = assert workspaceSchemaTest; pkgs.runCommand "nixorium-workspace-schema-test" {} ''
    touch "$out"
  '';
  home-files-schema = assert homeFilesSchemaTest; pkgs.runCommand "nixorium-home-files-schema-test" {} ''
    touch "$out"
  '';
  home-files-seed = import ./home-files-seed.nix { inherit pkgs; };
  workspace-resolution = assert workspaceResolutionTest; pkgs.runCommand "nixorium-workspace-resolution-test" {} ''
    touch "$out"
  '';
  nixorium = nixoriumPackage;
  nixorium-runtime = pkgs.runCommand "nixorium-runtime-test" {} ''
    mkdir -p repository "$TMPDIR/home"
    ${pkgs.git}/bin/git -C repository init -q
    ${pkgs.git}/bin/git -C repository config user.name Test
    ${pkgs.git}/bin/git -C repository config user.email test@example.invalid
    echo test > repository/README
    echo '{ outputs = { self }: {}; }' > repository/flake.nix
    ${pkgs.git}/bin/git -C repository add README flake.nix
    ${pkgs.git}/bin/git -C repository commit -qm initial
    ${pkgs.coreutils}/bin/env -i \
      HOME="$TMPDIR/home" \
      PATH=/nonexistent \
      ${nixoriumPackage}/bin/nixorium git review \
        --repo "$PWD/repository" \
        --json > report.json
    ${pkgs.jq}/bin/jq -e \
      '.operation == "git-review" and .state == "clean"' \
      report.json >/dev/null
    touch "$out"
  '';
  documentation-check = pkgs.runCommand "nixorium-documentation-check" {
    nativeBuildInputs = [ documentationGenerator ];
  } ''
    cp -R ${documentationSource} source
    chmod -R u+w source
    nixorium-docs --check --repo source
    touch "$out"
  '';
  # Compile once from code only; inspect checkout guidance at runtime.
  guidance-check = nixoriumPackage.overrideAttrs {
    pname = "nixorium-guidance-check";
    doCheck = false;
    buildPhase = ''
      runHook preBuild
      go test -tags guidance -c -o guidance-check ./cmd/nixorium
      runHook postBuild
    '';
    installPhase = ''
      install -D -m 0755 guidance-check "$out/bin/guidance-check"
    '';
    postFixup = "";
  };
  network-shell = pkgs.mkShell {
    packages = [ pkgs.nftables pkgs.iproute2 pkgs.util-linux pkgs.python3 pkgs.nix ];
  };
  git-backup-vm-tcg = import ./git-backup-vm.nix { inherit pkgs; useKVM = false; };
  onboarding-vm-tcg = import ./onboarding-vm.nix { inherit pkgs; useKVM = false; };
  management-vm-tcg = pkgs.testers.runNixOSTest (import ./management-vm.nix {
    inherit nixoriumPackage;
    useKVM = false;
  });
  host-diagnostics-vm-tcg = pkgs.testers.runNixOSTest (import ./host-diagnostics-vm.nix {
    inherit nixoriumPackage;
    useKVM = false;
  });
  internet-management-vm-tcg = pkgs.testers.runNixOSTest (import ./management-vm.nix {
    inherit nixoriumPackage;
    useKVM = false;
    internetOnly = true;
  });
  # Use the same patched toolchain as the shipped package, first on PATH.
  go-shell = pkgs.mkShell {
    packages = [ nixoriumPackage.go pkgs.git ];
  };
  # Pinned linters of the quick gate: ShellCheck for every shell script and
  # errcheck for unchecked Go error returns, run by scripts/lint.sh.
  lint-shell = pkgs.mkShell {
    packages = [ nixoriumPackage.go pkgs.errcheck pkgs.shellcheck pkgs.git ];
  };
  security-shell = pkgs.mkShell {
    packages = [ nixoriumPackage.go pkgs.go-tools pkgs.govulncheck pkgs.actionlint ];
  };
}
