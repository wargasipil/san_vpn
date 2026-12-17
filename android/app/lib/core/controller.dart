// The app's state: the membership, the connection, the members, the
// settings. Screens read it and call its methods; it talks to VpnApi.
import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';

import 'models.dart';
import 'update_check.dart';
import 'vpn_api.dart';

enum UpdateCheck { idle, checking, upToDate, available, failed }

class VpnController extends ChangeNotifier {
  VpnController(
    this.api, {
    this.fetchRelease = fetchLatestRelease,
    this.poll = const Duration(seconds: 3),
    this.checkUpdateAtStart = true,
  });

  final VpnApi api;
  final ReleaseFetcher fetchRelease;

  /// How often the status is read while the app shows; null in tests.
  final Duration? poll;

  /// Asks GitHub for a newer release when the app opens.
  final bool checkUpdateAtStart;

  bool loading = true;
  Profile? profile;
  VpnStatus status = const VpnStatus();
  List<Member> members = const [];
  final Map<String, int> latency = {};
  int? relayMs;
  AppInfo info = const AppInfo();
  PhoneChecks checks = const PhoneChecks();
  Release? release;
  UpdateCheck update = UpdateCheck.idle;
  bool busy = false;

  /// The user name for the Members screen's ssh line; empty for none.
  String sshUser = '';

  /// The last thing that went wrong, for a snack bar; cleared when shown.
  String? message;

  StreamSubscription<CoreEvent>? _sub;
  Timer? _timer;

  bool get joined => profile != null;

  Future<void> start() async {
    _sub = api.events.listen(_onEvent);
    profile = Profile.parse(await api.profile());
    info = await api.info();
    checks = await api.checks();
    sshUser = await api.pref('ssh_user');
    await _readStatus();
    loading = false;
    notifyListeners();
    if (poll != null) _timer = Timer.periodic(poll!, (_) => _readStatus(notify: true));
    if (joined) unawaited(refreshRelay());
    if (status.isUp) unawaited(refreshMembers(ping: false));
    if (checkUpdateAtStart) unawaited(checkUpdate());
  }

  Future<void> setSshUser(String user) async {
    sshUser = user;
    notifyListeners();
    await api.setPref('ssh_user', user);
  }

  @override
  void dispose() {
    _sub?.cancel();
    _timer?.cancel();
    super.dispose();
  }

  Future<void> _readStatus({bool notify = false}) async {
    status = VpnStatus.parse(await api.status());
    if (notify) notifyListeners();
  }

  void _onEvent(CoreEvent e) {
    switch (e.kind) {
      case 'state':
        final m = jsonDecode(e.data) as Map<String, dynamic>;
        final s = parseState(m['state'] as String?);
        final err = m['error'] as String? ?? '';
        status = status.copyWith(state: s, error: err);
        if (s == VpnState.stopped && err.isNotEmpty) message = err;
        if (s == VpnState.connected) unawaited(refreshRelay());
        unawaited(_readStatus(notify: true));
      case 'members':
        members = Member.parseList(e.data);
        unawaited(_readStatus(notify: true));
      case 'traffic':
        final m = jsonDecode(e.data) as Map<String, dynamic>;
        status = status.copyWith(rxBytes: (m['rx_bytes'] as num).toInt(), txBytes: (m['tx_bytes'] as num).toInt());
    }
    notifyListeners();
  }

  Future<void> _guard(Future<void> Function() f) async {
    busy = true;
    notifyListeners();
    try {
      await f();
    } catch (e) {
      message = _clean(e);
    } finally {
      busy = false;
      notifyListeners();
    }
  }

  static String _clean(Object e) {
    final s = e.toString();
    final i = s.indexOf(', ');
    // PlatformException(core, <message>, null, null) -> <message>
    if (s.startsWith('PlatformException(') && i > 0) {
      return s.substring(i + 2).replaceFirst(RegExp(r', (null|.*?), null\)$'), '');
    }
    return s;
  }

  Future<bool> join(String invite, String label) async {
    var ok = false;
    await _guard(() async {
      profile = Profile.parse(await api.join(invite.trim(), label.trim()));
      ok = profile != null;
      await _readStatus();
    });
    if (ok) unawaited(refreshRelay());
    return ok;
  }

  /// The big button.
  Future<void> toggle() => _guard(() async {
    if (status.isUp) {
      await api.disconnect();
      status = status.copyWith(state: VpnState.stopped);
      return;
    }
    if (!await api.connect()) {
      message = 'Android did not allow the VPN.';
      return;
    }
    status = status.copyWith(state: VpnState.connecting, error: '');
    checks = await api.checks();
  });

  /// Reads the member list, then (with ping) each awake member's round trip.
  Future<void> refreshMembers({bool ping = true}) async {
    members = Member.parseList(await api.members());
    notifyListeners();
    if (!ping) return;
    // Only members that are online and awake: a ping would wake an
    // on-demand member that sleeps.
    for (final m in members.where((m) => !m.self && m.online && !m.asleep)) {
      final ms = await api.pingMember(m.ip);
      if (ms >= 0) {
        latency[m.ip] = ms;
      } else {
        latency.remove(m.ip);
      }
      notifyListeners();
    }
  }

  Future<void> refreshRelay() async {
    final ms = await api.pingRelay();
    relayMs = ms >= 0 ? ms : null;
    notifyListeners();
  }

  Future<void> setIdle(int seconds) => _guard(() async {
    await api.setIdle(seconds);
    profile = profile?.copyWith(idleSeconds: seconds);
  });

  Future<void> setDns(bool on) => _guard(() async {
    await api.setDns(on);
    profile = profile?.copyWith(dns: on);
  });

  Future<void> leave() => _guard(() async {
    await api.leave();
    profile = null;
    members = const [];
    latency.clear();
    relayMs = null;
    status = const VpnStatus();
  });

  Future<void> dismissBatteryHint({bool open = false}) async {
    if (open) await api.openBatterySettings();
    await api.batteryHintDone();
    checks = PhoneChecks(
      privateDnsHost: checks.privateDnsHost,
      namesBlocked: checks.namesBlocked,
      batteryOptimized: checks.batteryOptimized,
      batteryHintDone: true,
    );
    notifyListeners();
  }

  bool get showBatteryHint => status.isUp && checks.batteryOptimized && !checks.batteryHintDone;

  Future<void> checkUpdate() async {
    update = UpdateCheck.checking;
    notifyListeners();
    try {
      release = await fetchRelease();
      update = release == null
          ? UpdateCheck.failed
          : isNewer(release!.version, info.appVersion)
          ? UpdateCheck.available
          : UpdateCheck.upToDate;
    } catch (_) {
      update = UpdateCheck.failed;
    }
    notifyListeners();
  }

  Future<void> openUpdate() async {
    final r = release;
    if (r != null) await api.openUrl(r.apkUrl ?? r.pageUrl);
  }

  String? takeMessage() {
    final m = message;
    message = null;
    return m;
  }
}
