{ pkgs }:
# The classroom view agent starts with a real GNOME automatic login and
# answers hello through the fixed connect command, locally and over SSH as the
# controller reaches clients. Disabled laboratories get no agent at all.
let
  nixoriumPackage = pkgs.callPackage ../pkgs/nixorium.nix {};
  agent = "${nixoriumPackage}/bin/nixorium-classroom-agent";
  python = pkgs.python3.withPackages (ps: [ ps.pygobject3 ]);
  clicker = pkgs.writeShellScript "classroom-view-click" ''
    export GI_TYPELIB_PATH="${pkgs.glib.out}/lib/girepository-1.0:${pkgs.gobject-introspection}/lib/girepository-1.0"
    exec ${python}/bin/python3 ${./classroom-view-click.py} "$@"
  '';
  superKey = pkgs.writeShellScript "classroom-view-key" ''
    export GI_TYPELIB_PATH="${pkgs.glib.out}/lib/girepository-1.0:${pkgs.gobject-introspection}/lib/girepository-1.0"
    exec ${python}/bin/python3 ${./classroom-view-key.py}
  '';
  f11Key = pkgs.writeShellScript "classroom-view-f11" ''
    export GI_TYPELIB_PATH="${pkgs.glib.out}/lib/girepository-1.0:${pkgs.gobject-introspection}/lib/girepository-1.0"
    exec ${python}/bin/python3 ${./classroom-view-f11.py}
  '';
  labSettings = {
    classroomView = true;
    deploymentMode = "laboratory";
    masterHostName = "pc99";
  };
in
pkgs.testers.runNixOSTest {
  name = "nixorium-classroom-view";
  nodes.client = { ... }: {
    imports = [ ../modules/classroom-view.nix ];
    _module.args = { inherit labSettings nixoriumPackage; hostName = "pc01"; isController = false; };
    virtualisation.memorySize = 3072;
    environment.systemPackages = [ pkgs.gnome-text-editor ];
    virtualisation.resolution = { x = 1280; y = 800; };
    services.displayManager.gdm.enable = true;
    services.desktopManager.gnome.enable = true;
    # As on Nixorium workstations: no modal welcome dialog over the top bar.
    # As on Nixorium computers (modules/desktop.nix): a blank screen is not
    # locked; loginctl lock-sessions still locks it.
    services.desktopManager.gnome.extraGSettingsOverrides = "[org.gnome.shell]\nwelcome-dialog-last-shown-version='9999'\n\n[org.gnome.desktop.screensaver]\nlock-enabled=false\n";
    services.displayManager.autoLogin = { enable = true; user = "student"; };
    users.users.student = { isNormalUser = true; uid = 1000; };
    services.openssh.enable = true;
    # A configuration change without a new kernel: the update notice says
    # the computer was updated, without asking for a restart.
    specialisation.updated.configuration.environment.etc."nixorium-test-update".text = "updated\n";
    system.stateVersion = "26.05";
  };
  testScript = ''
    client.wait_for_unit("display-manager.service")
    client.wait_until_succeeds("pgrep -u student gnome-shell", timeout=180)
    client.wait_until_succeeds("systemctl --user -M student@ is-active nixorium-classroom-agent", timeout=120)
    client.wait_until_succeeds("test \"$(stat -c %a:%U /run/user/1000/nixorium-classroom.sock)\" = 600:student", timeout=30)

    # No notice at boot. An update replacing the running system prepares one,
    # which the person sees only when the controller, after verifying the
    # computer, runs the fixed announce command (clientUpdateAnnounceCommand).
    client.succeed("test -d /run/nixorium && test ! -e /run/nixorium/update-notice.json")
    client.succeed("/run/current-system/specialisation/updated/bin/switch-to-configuration test")
    client.succeed("test -e /run/nixorium/update-pending.json && test ! -e /run/nixorium/update-notice.json")
    client.succeed("if [ -f /run/nixorium/update-pending.json ]; then mv -f /run/nixorium/update-pending.json /run/nixorium/update-notice.json; fi")
    client.succeed("grep -F '\"restart\":false' /run/nixorium/update-notice.json && test \"$(stat -c %a /run/nixorium/update-notice.json)\" = 644")
    client.sleep(3)
    client.fail("journalctl -b --no-pager | grep -F 'JS ERROR' | grep -i nixorium")

    # Local relay as root, then the same command over SSH like the controller.
    client.succeed("${agent} probe nixorium-classroom-connect | grep -F 'hello version=1' | grep -F 'user=student'")
    client.succeed("install -d -m 700 /root/.ssh && ssh-keygen -q -t ed25519 -N ''' -f /root/.ssh/id && cp /root/.ssh/id.pub /root/.ssh/authorized_keys")
    client.succeed("${agent} probe ssh -T -i /root/.ssh/id -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o ClearAllForwardings=yes -o ForwardAgent=no root@127.0.0.1 nixorium-classroom-connect | grep -F 'user=student'")

    # A real thumbnail of the student's screen, through the same relay.
    # The shell may still be starting its screen cast service: wait for it.
    client.wait_until_succeeds("${agent} probe --thumbnail /tmp/thumb.jpg nixorium-classroom-connect | grep -E '^thumbnail width=320 height=200 bytes=[0-9]{3,}'", timeout=60)
    client.succeed("test \"$(head -c 2 /tmp/thumb.jpg | od -An -tx1 | tr -d ' ')\" = ffd8")
    client.copy_from_machine("/tmp/thumb.jpg")

    # Remote control: input through the agent reaches the session (GNOME's
    # idle time restarts), with every key released afterwards.
    idle = "su - student -c 'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus gdbus call --session --dest org.gnome.Mutter.IdleMonitor --object-path /org/gnome/Mutter/IdleMonitor/Core --method org.gnome.Mutter.IdleMonitor.GetIdletime' | sed -n 's/.*uint64 \\([0-9]*\\).*/\\1/p'"
    client.sleep(6)
    client.succeed("test $(" + idle + ") -gt 4000")
    client.succeed("${agent} probe --input --thumbnail /tmp/thumb-input.jpg nixorium-classroom-connect | grep -F 'input.done'")
    client.succeed("test $(" + idle + ") -lt 3000")

    # The indicator stays visible but a student's click no longer stops the view.
    extensions = "su - student -c 'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus gnome-extensions "
    client.wait_until_succeeds(extensions + "info nixorium-classroom@nixorium.org' | grep -E 'State: (ENABLED|ACTIVE)'", timeout=60)
    # The capture ends with the last controller channel, so one stays open
    # (as the hub's does) while the clicks below need the capture running.
    client.execute("(sleep 45 | nixorium-classroom-connect >/dev/null 2>&1 &)")
    client.succeed("${agent} probe --thumbnail /tmp/thumb2.jpg nixorium-classroom-connect")
    client.sleep(2)
    client.screenshot("sharing-indicator")
    client.succeed("systemd-run --user -M student@ --wait --pipe --collect ${clicker} 1160 16")
    # Control: without the extension the same click stops screen sharing.
    client.succeed(extensions + "disable nixorium-classroom@nixorium.org'")
    client.sleep(2)
    client.succeed("${agent} probe --thumbnail /tmp/thumb3.jpg nixorium-classroom-connect")
    client.fail("systemd-run --user -M student@ --wait --pipe --collect ${clicker} 1160 16")

    # A new screen size closes Mutter's stream: the next request records the
    # new screen and input still works (no stale frame, no "Unknown stream").
    client.succeed("${agent} probe --thumbnail /tmp/thumb4.jpg nixorium-classroom-connect | grep -F 'height=200'")
    connector = client.succeed("for status in /sys/class/drm/card*-*/status; do grep -qx connected $status && basename $(dirname $status) | cut -d- -f2-; done | head -1").strip()
    gdctl = "su - student -c 'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus ${pkgs.mutter}/bin/gdctl "
    mode = client.succeed(gdctl + "show --modes' | grep -o '1024x768@[0-9.]*' | head -1").strip()
    client.succeed(gdctl + "set --logical-monitor --primary --monitor " + connector + " --mode " + mode + "'")
    client.sleep(2)
    client.succeed("${agent} probe --input --thumbnail /tmp/thumb5.jpg nixorium-classroom-connect | tee /dev/stderr | grep -F 'input.done'")
    client.succeed("${agent} probe --thumbnail /tmp/thumb6.jpg nixorium-classroom-connect | grep -F 'width=320 height=240'")

    # The teacher's lock covers the screen and takes the keyboard: Super no
    # longer opens the overview until the computer is unlocked. The screen
    # stays visible to the teacher.
    client.succeed(extensions + "enable nixorium-classroom@nixorium.org'")
    client.wait_until_succeeds(extensions + "info nixorium-classroom@nixorium.org' | grep -E 'State: (ENABLED|ACTIVE)'", timeout=60)
    super_key = "systemd-run --user -M student@ --wait --pipe --collect ${superKey}"
    client.wait_until_succeeds(super_key, timeout=30)
    client.succeed("${agent} probe --lock on nixorium-classroom-connect | grep -F 'lock.state locked=true'")
    client.fail(super_key)
    client.succeed("${agent} probe --thumbnail /tmp/thumb-lock.jpg nixorium-classroom-connect")
    client.sleep(1)
    client.screenshot("classroom-lock")
    client.succeed("${agent} probe --lock off nixorium-classroom-connect | grep -F 'lock.state locked=false'")
    client.succeed(super_key)

    # The teacher's screen covers the student's, above a lock, and takes
    # the keyboard while it is shown; afterwards the lock remains.
    classroom_property = "su - student -c 'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus gdbus call --session --dest org.nixorium.Classroom --object-path /org/nixorium/Classroom --method org.freedesktop.DBus.Properties.Get org.nixorium.Classroom "
    client.succeed("${agent} probe --lock on nixorium-classroom-connect")
    client.succeed("(${agent} probe --show /tmp/thumb.jpg 12 nixorium-classroom-connect > /tmp/show.log 2>&1 &)")
    client.wait_until_succeeds("grep -F broadcast.shown /tmp/show.log", timeout=20)
    client.succeed(classroom_property + "Broadcasting' | grep -F true")
    client.sleep(1)
    client.screenshot("classroom-broadcast")
    client.fail(super_key)
    client.wait_until_succeeds("test $(grep -c broadcast.shown /tmp/show.log) -ge 2", timeout=40)
    client.succeed(classroom_property + "Broadcasting' | grep -F false")
    client.succeed(classroom_property + "Locked' | grep -F true")
    client.succeed("${agent} probe --lock off nixorium-classroom-connect")
    client.succeed(super_key)

    # The teacher's message is drawn above everything, the lock included,
    # and takes no keyboard unless the computer is locked. Markup is only
    # text, "unlock" ends with the lock, a number of seconds ends by itself,
    # and a new message replaces the previous one.
    client.succeed("${agent} probe --lock on nixorium-classroom-connect")
    client.succeed("${agent} probe --message '<b>Exam</b> in progress. Wait for the teacher.' unlock nixorium-classroom-connect | grep -F 'message.shown'")
    client.succeed(classroom_property + "MessageShown' | grep -F true")
    client.sleep(1)
    client.screenshot("classroom-message-locked")
    client.fail(super_key)
    client.succeed("${agent} probe --lock off nixorium-classroom-connect")
    client.wait_until_succeeds(classroom_property + "MessageShown' | grep -F false", timeout=10)
    client.succeed("${agent} probe --message 'Back in a minute' 0 nixorium-classroom-connect | grep -F 'message.shown'")
    client.succeed(classroom_property + "MessageShown' | grep -F true")
    client.succeed(super_key)
    client.succeed("${agent} probe --message 'Second message' 4 nixorium-classroom-connect | grep -F 'message.shown'")
    client.sleep(1)
    client.screenshot("classroom-message")
    client.wait_until_succeeds(classroom_property + "MessageShown' | grep -F false", timeout=20)
    client.succeed("${agent} probe --message 'To be removed' 0 nixorium-classroom-connect")
    client.succeed("${agent} probe --message-hide nixorium-classroom-connect | grep -F 'message.hidden'")
    client.succeed(classroom_property + "MessageShown' | grep -F false")
    client.fail("${agent} probe --message \"$(printf 'a\\tb')\" 0 nixorium-classroom-connect")
    client.succeed(classroom_property + "MessageShown' | grep -F false")
    client.fail("journalctl -b --no-pager | grep -F 'JS ERROR' | grep -i nixorium")

    # While the teacher controls the computer, a banner says so: it comes
    # with the first input and goes when the control ends.
    client.succeed(classroom_property + "Controlled' | grep -F false")
    client.succeed("(${agent} probe --control 12 --thumbnail /tmp/thumb-control.jpg nixorium-classroom-connect > /tmp/control.log 2>&1 &)")
    client.wait_until_succeeds("grep -F input.done /tmp/control.log", timeout=30)
    client.wait_until_succeeds(classroom_property + "Controlled' | grep -F true", timeout=10)
    client.sleep(1)
    client.screenshot("classroom-control")
    client.wait_until_succeeds(classroom_property + "Controlled' | grep -F false", timeout=30)
    client.fail("journalctl -b --no-pager | grep -F 'JS ERROR' | grep -i nixorium")

    # While a window is full screen GNOME hides the top bar and its sharing
    # icon: the extension then shows its own small indicator, and only then.
    # One controller channel stays open, as the hub's does, or the capture
    # (and the indicator with it) ends between the probes.
    client.execute("(sleep 45 | nixorium-classroom-connect >/dev/null 2>&1 &)")
    client.succeed("systemd-run --user -M student@ --collect --unit classroom-view-editor ${pkgs.gnome-text-editor}/bin/gnome-text-editor")
    client.sleep(8)
    client.succeed("systemctl --user -M student@ is-active classroom-view-editor")
    client.screenshot("classroom-editor-window")
    client.succeed("${agent} probe --thumbnail /tmp/thumb-fullscreen.jpg nixorium-classroom-connect")
    client.wait_until_succeeds(classroom_property + "IndicatorShown' | grep -F false", timeout=10)
    client.succeed("systemd-run --user -M student@ --wait --pipe --collect ${f11Key}")
    client.succeed("${agent} probe --thumbnail /tmp/thumb-fullscreen.jpg nixorium-classroom-connect")
    client.wait_until_succeeds(classroom_property + "IndicatorShown' | grep -F true", timeout=10)
    client.sleep(1)
    client.screenshot("classroom-fullscreen-indicator")
    client.succeed("systemd-run --user -M student@ --wait --pipe --collect ${f11Key}")
    client.wait_until_succeeds(classroom_property + "IndicatorShown' | grep -F false", timeout=10)
    client.succeed("systemctl --user -M student@ stop classroom-view-editor")
    client.fail("journalctl -b --no-pager | grep -F 'JS ERROR' | grep -i nixorium")

    # When the teacher saves a picture of the screen, the student's screen
    # says so for a few seconds. Only the known kinds are accepted.
    client.succeed("${agent} probe --notice screenshot nixorium-classroom-connect | grep -F 'notice.shown'")
    client.succeed(classroom_property + "NoticeKind' | grep -F screenshot")
    client.sleep(1)
    client.screenshot("classroom-notice-screenshot")
    client.wait_until_succeeds(classroom_property + "NoticeKind' | grep -vF screenshot", timeout=20)
    client.fail("${agent} probe --notice 'Free text' nixorium-classroom-connect")
    client.succeed(classroom_property + "NoticeKind' | grep -vF screenshot")

    # Files sent to the desktop belong to the student and are never
    # executable; links are not sent and nothing on the desktop is replaced.
    client.succeed("mkdir -p /tmp/share/Lesson && echo notes > /tmp/share/Lesson/notes.txt && printf 'ls\\n' > /tmp/share/run.sh && chmod 755 /tmp/share/run.sh && ln -s /etc/shadow /tmp/share/secret")
    client.succeed("${agent} probe --send /tmp/share nixorium-classroom-connect | grep -F 'files.done Lesson, run.sh'")
    client.succeed("test \"$(stat -c %U:%a /home/student/Desktop/Lesson /home/student/Desktop/Lesson/notes.txt /home/student/Desktop/run.sh | tr '\\n' ' ')\" = 'student:755 student:644 student:644 '")
    client.succeed("grep -qx notes /home/student/Desktop/Lesson/notes.txt && test ! -e /home/student/Desktop/secret")
    client.succeed("${agent} probe --send /tmp/share nixorium-classroom-connect | grep -F 'files.done Lesson (2), run (2).sh'")
    client.succeed("test -z \"$(ls -A /home/student/.local/share/nixorium-classroom)\"")

    # Collecting copies the desktop without changing it: the contents
    # arrive with explicit modes, links stay out, and the student keeps
    # every file.
    client.succeed("ln -s /etc/shadow /home/student/Desktop/shadow && install -d /tmp/collected")
    client.succeed(classroom_property + "NoticeKind' | grep -vF collect")
    client.succeed("${agent} probe --collect /tmp/collected nixorium-classroom-connect | tee /dev/stderr | grep -F 'collect.done Lesson, Lesson (2), run (2).sh, run.sh skipped=0'")
    client.succeed("grep -qx notes /tmp/collected/Lesson/notes.txt && grep -qx notes '/tmp/collected/Lesson (2)/notes.txt' && test ! -e /tmp/collected/shadow")
    # The agent does not tell by itself (a review lists and ends too): the
    # controller asks for the notice once a collection succeeded, which the
    # probe stands in for here. The notice uses the extension's own words
    # and goes by itself.
    client.succeed(classroom_property + "NoticeKind' | grep -vF collect")
    client.succeed("${agent} probe --notice collect nixorium-classroom-connect | grep -F 'notice.shown'")
    client.succeed(classroom_property + "NoticeKind' | grep -F collect")
    client.sleep(1)
    client.screenshot("classroom-notice-collect")
    client.wait_until_succeeds(classroom_property + "NoticeKind' | grep -vF collect", timeout=20)
    client.succeed("test \"$(stat -c %a /tmp/collected/Lesson /tmp/collected/Lesson/notes.txt /tmp/collected/run.sh | tr '\\n' ' ')\" = '755 644 644 '")
    client.succeed("test -L /home/student/Desktop/shadow && grep -qx notes /home/student/Desktop/Lesson/notes.txt && test -f '/home/student/Desktop/run (2).sh'")

    # A locked screen cannot be captured; the teacher is told why. The
    # capture stops after 30 idle seconds, then the screen is locked.
    client.sleep(35)
    client.succeed("loginctl lock-sessions")
    client.sleep(3)
    client.succeed("(${agent} probe --thumbnail /tmp/thumb-locked.jpg nixorium-classroom-connect || true) | grep -F 'code=screen-locked'")
    # GNOME's SetActive(false) would lift a password lock too: the agent never
    # wakes a locked session, so it is still locked.
    client.succeed("loginctl show-session \"$(loginctl list-sessions --no-legend | awk '$3 == \"student\" { print $1; exit }')\" -p LockedHint | grep -Fx LockedHint=yes")
    client.succeed("loginctl unlock-sessions")
    client.wait_until_succeeds("loginctl show-session \"$(loginctl list-sessions --no-legend | awk '$3 == \"student\" { print $1; exit }')\" -p LockedHint | grep -Fx LockedHint=no", timeout=20)

    # A screen that is only blank (Nixorium never locks it) is woken for the
    # classroom view and captured.
    saver = "su - student -c 'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus gdbus call --session --dest org.gnome.ScreenSaver --object-path /org/gnome/ScreenSaver --method org.gnome.ScreenSaver."
    client.succeed(saver + "SetActive true'")
    client.wait_until_succeeds(saver + "GetActive' | grep -F true", timeout=10)
    client.succeed("loginctl show-session \"$(loginctl list-sessions --no-legend | awk '$3 == \"student\" { print $1; exit }')\" -p LockedHint | grep -Fx LockedHint=no")
    client.succeed("${agent} probe --thumbnail /tmp/thumb-blank.jpg nixorium-classroom-connect | grep -E '^thumbnail width='")

    # A blank screen disables the extension (GNOME's lock screen mode, even
    # without a password), but the teacher's lock comes back when it wakes.
    # Disabling the extension any other way still ends the lock.
    extension_active = extensions + "info nixorium-classroom@nixorium.org' | grep -qE 'State: (ENABLED|ACTIVE)'"
    client.succeed("${agent} probe --lock on nixorium-classroom-connect | grep -F 'lock.state locked=true'")
    client.succeed(saver + "SetActive true'")
    client.wait_until_succeeds(saver + "GetActive' | grep -F true", timeout=10)
    client.wait_until_succeeds("! " + extension_active, timeout=30)
    client.succeed(saver + "SetActive false'")
    client.wait_until_succeeds(saver + "GetActive' | grep -F false", timeout=10)
    client.wait_until_succeeds(extension_active, timeout=30)
    client.wait_until_succeeds(classroom_property + "Locked' | grep -F true", timeout=30)
    client.fail(super_key)
    client.succeed(extensions + "disable nixorium-classroom@nixorium.org'")
    client.succeed(extensions + "enable nixorium-classroom@nixorium.org'")
    client.wait_until_succeeds(extension_active, timeout=30)
    client.wait_until_succeeds(classroom_property + "Locked' | grep -F false", timeout=30)
    client.succeed(super_key)

    # A lock or an unlock sent to a blank screen wakes it, reaches the
    # extension and lets the screen go blank again (nobody touched it).
    client.succeed(saver + "SetActive true'")
    client.wait_until_succeeds(saver + "GetActive' | grep -F true", timeout=10)
    client.wait_until_succeeds("! " + extension_active, timeout=30)
    client.succeed("${agent} probe --lock on nixorium-classroom-connect | grep -F 'lock.state locked=true'")
    client.wait_until_succeeds(saver + "GetActive' | grep -F true", timeout=10)
    client.succeed("${agent} probe --lock off nixorium-classroom-connect | grep -F 'lock.state locked=false'")
    client.wait_until_succeeds(saver + "GetActive' | grep -F true", timeout=10)
    client.succeed(saver + "SetActive false'")
    client.wait_until_succeeds(extension_active, timeout=30)
    client.succeed(classroom_property + "Locked' | grep -F false")

    # A message sent to a blank screen wakes it and is shown.
    client.succeed(saver + "SetActive true'")
    client.wait_until_succeeds(saver + "GetActive' | grep -F true", timeout=10)
    client.wait_until_succeeds("! " + extension_active, timeout=30)
    client.succeed("${agent} probe --message 'On a blank screen' 0 nixorium-classroom-connect | grep -F 'message.shown'")
    client.succeed(saver + "GetActive' | grep -F false")
    client.succeed(classroom_property + "MessageShown' | grep -F true")
    client.succeed("${agent} probe --message-hide nixorium-classroom-connect | grep -F 'message.hidden'")

    # The teacher's screen wakes a blank screen and, like a video player,
    # asks GNOME not to blank it while it is shown; the request ends with it.
    inhibited = "su - student -c 'DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus gdbus call --session --dest org.gnome.SessionManager --object-path /org/gnome/SessionManager --method org.gnome.SessionManager.IsInhibited 8'"
    client.succeed(inhibited + " | grep -F false")
    client.succeed(saver + "SetActive true'")
    client.wait_until_succeeds(saver + "GetActive' | grep -F true", timeout=10)
    client.wait_until_succeeds("! " + extension_active, timeout=30)
    client.succeed("(${agent} probe --show /tmp/thumb.jpg 8 nixorium-classroom-connect > /tmp/show-blank.log 2>&1 &)")
    client.wait_until_succeeds("grep -F broadcast.shown /tmp/show-blank.log", timeout=20)
    client.succeed(saver + "GetActive' | grep -F false")
    client.succeed(classroom_property + "Broadcasting' | grep -F true")
    client.succeed(inhibited + " | grep -F true")
    # The second reply is the end of the showing.
    client.wait_until_succeeds("test $(grep -c broadcast.shown /tmp/show-blank.log) -ge 2", timeout=30)
    client.wait_until_succeeds(inhibited + " | grep -F false", timeout=10)
    # Nobody touched the computer: the screen woken for the showing is blank again.
    client.wait_until_succeeds(saver + "GetActive' | grep -F true", timeout=10)
    client.succeed(saver + "SetActive false'")
    client.wait_until_succeeds(extension_active, timeout=30)
    client.wait_until_succeeds(classroom_property + "Broadcasting' | grep -F false", timeout=30)

    # The student's terminal cannot stop the agent or its extension helper:
    # a manual stop is refused, and a killed agent starts again by itself.
    client.fail("systemctl --user -M student@ stop nixorium-classroom-agent")
    client.fail("systemctl --user -M student@ stop nixorium-classroom-extension")
    client.succeed("systemctl --user -M student@ is-active nixorium-classroom-agent")
    old_pid = client.succeed("systemctl --user -M student@ show -p MainPID --value nixorium-classroom-agent").strip()
    client.succeed(f"kill -9 {old_pid}")
    client.wait_until_succeeds(f"pid=$(systemctl --user -M student@ show -p MainPID --value nixorium-classroom-agent); test \"$pid\" != 0 -a \"$pid\" != {old_pid}", timeout=30)
    client.wait_until_succeeds("${agent} probe nixorium-classroom-connect | grep -F 'hello version=1'", timeout=30)

    # A frozen agent (SIGSTOP) keeps its socket but answers nothing: the relay
    # gives up on it within seconds and says no-agent, never "off", and it
    # works again after SIGCONT.
    frozen = client.succeed("systemctl --user -M student@ show -p MainPID --value nixorium-classroom-agent").strip()
    client.succeed(f"kill -STOP {frozen}")
    client.succeed("(timeout 30 ${agent} probe nixorium-classroom-connect || true) | grep -F 'code=no-agent'")
    client.succeed(f"kill -CONT {frozen}")
    client.wait_until_succeeds("${agent} probe nixorium-classroom-connect | grep -F 'hello version=1'", timeout=30)

    # While the agent does not answer (its socket is gone) the controller gets
    # a clear error, not a hang: the card says "Monitoring stopped on this PC".
    client.succeed("rm /run/user/1000/nixorium-classroom.sock")
    client.fail("${agent} probe nixorium-classroom-connect")
    client.succeed("(${agent} probe nixorium-classroom-connect || true) | grep -F 'code=no-agent'")
    # systemd starts the agent again, with a new socket.
    pid = client.succeed("systemctl --user -M student@ show -p MainPID --value nixorium-classroom-agent").strip()
    client.succeed(f"kill -9 {pid}")
    client.wait_until_succeeds("${agent} probe nixorium-classroom-connect | grep -F 'hello version=1'", timeout=30)
    # An ordinary user cannot use the root relay.
    client.fail("su student -s /bin/sh -c '${agent} connect < /dev/null'")
  '';
}
