// The app's view of the core and of Android, behind one interface so the
// screens can be tested with a fake (test/fake_api.dart).
import 'package:flutter/services.dart';

/// One event of the core's Callback.onEvent: kind is state, members,
/// traffic or log; data is JSON.
class CoreEvent {
  const CoreEvent(this.kind, this.data);
  final String kind;
  final String data;
}

/// What the app and phone report about themselves (MainActivity.info).
class AppInfo {
  const AppInfo({this.appVersion = '', this.build = 0, this.coreVersion = '', this.device = ''});
  final String appVersion;
  final int build;
  final String coreVersion;
  final String device;
}

/// Phone settings that get in the way (MainActivity.checks).
class PhoneChecks {
  const PhoneChecks({
    this.privateDnsHost = '',
    this.namesBlocked = false,
    this.batteryOptimized = false,
    this.batteryHintDone = true,
  });
  final String privateDnsHost;
  final bool namesBlocked;
  final bool batteryOptimized;
  final bool batteryHintDone;
}

abstract class VpnApi {
  Future<String> profile();
  Future<String> join(String invite, String label);

  /// Asks Android's VPN consent the first time; false when refused.
  Future<bool> connect();
  Future<void> disconnect();
  Future<String> status();
  Future<String> members();

  /// Round trips in ms, or -1.
  Future<int> pingRelay();
  Future<int> pingMember(String ip);
  Future<void> setIdle(int seconds);
  Future<void> setDns(bool on);
  Future<void> leave();
  Future<AppInfo> info();
  Future<PhoneChecks> checks();
  Future<void> batteryHintDone();
  Future<bool> openVpnSettings();
  Future<bool> openBatterySettings();
  Future<bool> openUrl(String url);

  /// The app's own small settings (the SSH user), kept by Android.
  Future<String> pref(String key);
  Future<void> setPref(String key, String value);
  Stream<CoreEvent> get events;
}

/// The real one: MainActivity's channels.
class ChannelVpnApi implements VpnApi {
  static const _m = MethodChannel('id.getresolved.sanvpn/core');
  static const _e = EventChannel('id.getresolved.sanvpn/events');

  Future<T> _call<T>(String method, [Map<String, Object?>? args]) async =>
      (await _m.invokeMethod<T>(method, args)) as T;

  @override
  Future<String> profile() => _call<String>('profile');
  @override
  Future<String> join(String invite, String label) => _call<String>('join', {'invite': invite, 'label': label});
  @override
  Future<bool> connect() async => await _call<String>('connect') == 'ok';
  @override
  Future<void> disconnect() => _m.invokeMethod('disconnect');
  @override
  Future<String> status() => _call<String>('status');
  @override
  Future<String> members() => _call<String>('members');
  @override
  Future<int> pingRelay() async => await _call<int>('pingRelay');
  @override
  Future<int> pingMember(String ip) async => await _call<int>('pingMember', {'ip': ip});
  @override
  Future<void> setIdle(int seconds) => _m.invokeMethod('setIdle', {'seconds': seconds});
  @override
  Future<void> setDns(bool on) => _m.invokeMethod('setDns', {'on': on});
  @override
  Future<void> leave() => _m.invokeMethod('leave');
  @override
  Future<void> batteryHintDone() => _m.invokeMethod('batteryHintDone');
  @override
  Future<bool> openVpnSettings() async => await _call<bool>('openVpnSettings');
  @override
  Future<bool> openBatterySettings() async => await _call<bool>('openBatterySettings');
  @override
  Future<bool> openUrl(String url) async => await _call<bool>('openUrl', {'url': url});

  @override
  Future<String> pref(String key) async => await _m.invokeMethod<String>('pref', {'key': key}) ?? '';
  @override
  Future<void> setPref(String key, String value) => _m.invokeMethod('setPref', {'key': key, 'value': value});

  @override
  Future<AppInfo> info() async {
    final m = await _call<Map<Object?, Object?>>('info');
    return AppInfo(
      appVersion: m['app_version'] as String? ?? '',
      build: (m['build'] as num?)?.toInt() ?? 0,
      coreVersion: m['core_version'] as String? ?? '',
      device: m['device'] as String? ?? '',
    );
  }

  @override
  Future<PhoneChecks> checks() async {
    final m = await _call<Map<Object?, Object?>>('checks');
    return PhoneChecks(
      privateDnsHost: m['private_dns_host'] as String? ?? '',
      namesBlocked: m['names_blocked'] as bool? ?? false,
      batteryOptimized: m['battery_optimized'] as bool? ?? false,
      batteryHintDone: m['battery_hint_done'] as bool? ?? true,
    );
  }

  @override
  Stream<CoreEvent> get events => _e.receiveBroadcastStream().map((e) {
    final m = e as Map<Object?, Object?>;
    return CoreEvent(m['kind'] as String? ?? '', m['data'] as String? ?? '');
  });
}
