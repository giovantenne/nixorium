{ lib, pkgs }:
let
  catalog = import ../templates/site/workspace-catalog.nix;
  profileJSON = builtins.readFile ../templates/site/workspace-profile.json;
  programmingJSON = builtins.readFile ../templates/site/workspace-profile.programming.example.json;
  resolve = import ../lib/resolve-workspace-profile.nix { inherit lib pkgs; };
  core = [ "gnome-shell" "gnomeExtensions.dash-to-dock" "nautilus" "gnome-text-editor" ];
  presets = (builtins.fromJSON (builtins.readFile ../templates/site/software-presets.json)).presets;
  resolveFor = packages: clients: candidate: resolve {
    inherit catalog;
    profileJSON = candidate;
    controllerName = "pc99";
    clientNames = clients;
    hostPackages = lib.genAttrs ([ "pc99" ] ++ clients) (_: packages ++ core);
  };
  initial = builtins.fromJSON (builtins.readFile ../templates/site/lab-software.json);
  initialPackages = map (entry: entry.package) initial.packages;
  example = resolveFor initialPackages [ "pc01" ] profileJSON;
  programmingPreset = builtins.head (builtins.filter (preset: preset.id == "programming") presets);
  programming = resolveFor programmingPreset.packages [ "pc01" ] programmingJSON;
  programmingExtensions = programming.effective.vscode.extensions;
  # Generated editor settings; the seed derivation itself is not built here.
  seedSettings = resolution: (import ../lib/build-workspace-seed.nix { inherit lib pkgs; } resolution).vscodeSettings;
  programmingSettings = seedSettings programming;
  withoutJava = resolveFor (initialPackages ++ [ "vscode" ]) []
    ''{"schemaVersion":1,"vscode":{"extensions":["ritwickdey.liveserver"]}}'';
  rejects = value: !(builtins.tryEval (builtins.deepSeq value true)).success;
  templateArguments =
    ((import ../templates/site/flake.nix).outputs {
      self = {};
      nixpkgs = {};
      nixorium.lib = {
        packageBase = {};
        evalLabSettings = settings: settings.lab;
        mkLab = args: { capturedArguments = args; };
      };
    }).capturedArguments;
  # Workspace validation can inspect system packages, whose modules need flake
  # revision metadata. Output names must exist before that guarded value runs.
  recursiveOutputs = (import ../templates/site/flake.nix).outputs {
    self = recursiveOutputs // { rev = "fixture-revision"; outPath = ../templates/site; };
    nixpkgs = {};
    nixorium.lib = {
      packageBase = {};
      evalLabSettings = settings: settings.lab;
      workspaceProfileSchemaVersion = 1;
      mkLab = args:
        assert !(args ? workspaceCatalog) || args.deploymentSelf.rev == "fixture-revision";
        { guarded = true; validationStillRuns = throw "fixture guard"; };
    };
  };
  homeArgs = {
    inherit pkgs lib;
    labSettings = { studentUser = "learner"; teacherUser = "instructor"; };
    labAssets = {
      mimeApps = ../templates/site/assets/mimeapps.list;
      vscodeSettings = ../templates/site/assets/vscode-settings.json;
    };
    hostSoftwarePackages = [ "chromium" "vscode" "nodejs" ];
  };
  packageSearch = (import ../lib/software-packages.nix { inherit lib pkgs; allowUnfree = true; }).search;
  homeScript = (import ../templates/site/modules/home-profile.nix homeArgs)
    .system.activationScripts.siteHomeProfile.text;
  staffLines = script: builtins.filter (line:
    lib.hasInfix "/home/admin/" line || lib.hasInfix "/home/instructor/" line
  ) (lib.splitString "\n" script);
in
assert builtins.pathExists ../templates/site/workspace-profile.json;
assert profileJSON == builtins.readFile ../templates/site/workspace-profile.example.json;
assert recursiveOutputs.guarded;
assert rejects recursiveOutputs.validationStillRuns;
assert templateArguments.workspaceCatalog == catalog;
assert templateArguments.workspaceProfileJSON == profileJSON;
assert catalog.baseline == { schemaVersion = 1; };
assert builtins.all (preset: builtins.all (clients:
  let result = resolveFor preset.packages clients profileJSON;
  in builtins.deepSeq result (builtins.length result.targets == 1 + builtins.length clients)
) [ [] [ "pc01" "pc02" ] ]) presets;
assert !(example.effective ? vscode) && example.extensions == [];
assert !(builtins.elem "vscode" example.requiredPackages);
assert rejects (resolveFor (lib.remove "chromium" initialPackages) [] profileJSON);
assert rejects (resolveFor initialPackages [] ''{"schemaVersion":1,"vscode":{"extensions":["ritwickdey.liveserver"]}}'');
assert builtins.deepSeq (resolveFor (initialPackages ++ [ "vscode" ]) [] ''{"schemaVersion":1,"vscode":{"extensions":["ritwickdey.liveserver"]}}'') true;
# Programming is the only profile tailored with editor extensions. Its
# toolchains, database client and every extension resolve from the pin.
assert map (entry: entry.id) programming.extensions == programmingExtensions;
assert builtins.length programmingExtensions == 15;
assert builtins.elem "ms-python.vscode-pylance" programmingExtensions;
assert builtins.elem "mysql-workbench.desktop" programming.effective.desktop.favorites;
assert builtins.all (package: builtins.elem package programming.requiredPackages)
  [ "gcc" "gdb" "jdk25" "maven" "php" "python3" "vscode" "mysql-workbench" ];
# The seed derivation must evaluate without reading any built output: update
# reviews and CI evaluate with import-from-derivation disabled.
assert builtins.isString
  (import ../lib/build-workspace-seed.nix { inherit lib pkgs; } programming).drvPath;
# The Java extension runs on the lab's JDK; a profile without it is untouched.
assert programmingSettings."java.jdt.ls.java.home" == pkgs.jdk25.home;
assert programmingSettings."java.configuration.runtimes"
  == [ { name = "JavaSE-25"; path = pkgs.jdk25.home; default = true; } ];
assert !(builtins.any (lib.hasPrefix "java.") (builtins.attrNames (seedSettings withoutJava)));
assert !(builtins.any (lib.hasPrefix "java.") (builtins.attrNames (seedSettings example)));
assert rejects (resolveFor initialPackages [] programmingJSON);
assert rejects (resolveFor (lib.remove "gdb" programmingPreset.packages) [] programmingJSON);
# Staff homes get editor settings only; the student home comes from the seed.
assert !(lib.hasInfix "/share/vscode/extensions/" homeScript);
# Extension search spans publishers and lists only selectable identifiers.
assert builtins.elem "vscode-extensions.ms-python.vscode-pylance"
  (map (item: item.id) (packageSearch { query = "vscode-extensions.pylance"; limit = 40; }));
assert builtins.all (item: builtins.length (lib.splitString "." item.id) == 3)
  (packageSearch { query = "vscode-extensions.python"; limit = 40; });
assert builtins.filter (entry: entry.writable) programming.extensions != [];
assert !(lib.hasInfix "learner" homeScript);
assert staffLines homeScript != [];
true
