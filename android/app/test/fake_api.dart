import 'dart:async';
import 'dart:convert';

import 'package:san_vpn/core/vpn_api.dart';

/// A phone with no Android: what the channels would answer, from fields
/// the tests set, plus a record of every call.
class FakeApi implements VpnApi {
  FakeApi({this.joined = true, String? state}) : state = state ?? (joined ? 'connected' : 'stopped');

  bool joined;
  String state;
  bool consent = true;
  String? joinError;
  bool dns = true;
  int idle = 0;
  PhoneChecks phoneChecks = const PhoneChecks();
  final calls = <String>[];
  final prefs = <String, String>{};
  final _events = StreamController<CoreEvent>.broadcast();

  void emit(String kind, String data) => _events.add(CoreEvent(kind, data));

  String get profileJson => jsonEncode({
    'name': 'pixel',
    'label': 'Pixel 7',
    'fqdn': 'pixel.vpn',
    'ip': '10.77.0.5',
    'prefix_len': 24,
    'network': '10.77.0.0/24',
    'relay': 'https://sanvpn-relay-abc123.a.run.app',
    'public_key': 'x',
    'domain': 'vpn',
    'dns': dns,
    if (dns) 'dns_server': '10.77.0.254',
    'idle_seconds': idle,
    'mtu': 1420,
    'joined': '2026-12-17T03:00:00Z',
  });

  static final membersJson = jsonEncode([
    {
      'name': 'pixel',
      'fqdn': 'pixel.vpn',
      'ip': '10.77.0.5',
      'self': true,
      'online': true,
      'rx_bytes': 0,
      'tx_bytes': 0,
    },
    {'name': 'office', 'fqdn': 'office.vpn', 'ip': '10.77.0.1', 'online': true, 'rx_bytes': 0, 'tx_bytes': 0},
    {'name': 'home', 'fqdn': 'home.vpn', 'ip': '10.77.0.2', 'online': true, 'rx_bytes': 0, 'tx_bytes': 0},
    {'name': 'build-pc', 'fqdn': 'build-pc.vpn', 'ip': '10.77.0.4', 'online': true, 'rx_bytes': 0, 'tx_bytes': 0},
    {'name': 'vps-sg', 'fqdn': 'vps-sg.vpn', 'ip': '10.77.0.3', 'online': true, 'rx_bytes': 0, 'tx_bytes': 0},
    {
      'name': 'laptop',
      'fqdn': 'laptop.vpn',
      'ip': '10.77.0.6',
      'online': false,
      'last_handshake': '2026-12-17T08:00:00Z',
      'rx_bytes': 0,
      'tx_bytes': 0,
    },
  ]);

  static const pings = {'10.77.0.1': 12, '10.77.0.2': 21, '10.77.0.4': 9, '10.77.0.3': 44};

  @override
  Future<String> profile() async => joined ? profileJson : '';

  @override
  Future<String> join(String invite, String label) async {
    calls.add('join $invite $label');
    if (joinError != null) throw Exception(joinError);
    joined = true;
    state = 'stopped';
    return profileJson;
  }

  @override
  Future<bool> connect() async {
    calls.add('connect');
    if (consent) state = 'connecting';
    return consent;
  }

  @override
  Future<void> disconnect() async {
    calls.add('disconnect');
    state = 'stopped';
  }

  @override
  Future<String> status() async => jsonEncode({
    'state': state,
    'members': 5,
    'online': state == 'stopped' ? 0 : 4,
    'rx_bytes': state == 'stopped' ? 0 : 8400000,
    'tx_bytes': state == 'stopped' ? 0 : 1200000,
  });

  @override
  Future<String> members() async => state == 'stopped' ? '[]' : membersJson;

  @override
  Future<int> pingRelay() async => 38;

  @override
  Future<int> pingMember(String ip) async {
    calls.add('ping $ip');
    return pings[ip] ?? -1;
  }

  @override
  Future<void> setIdle(int seconds) async {
    calls.add('setIdle $seconds');
    idle = seconds;
  }

  @override
  Future<void> setDns(bool on) async {
    calls.add('setDns $on');
    dns = on;
  }

  @override
  Future<void> leave() async {
    calls.add('leave');
    joined = false;
    state = 'stopped';
  }

  @override
  Future<AppInfo> info() async =>
      const AppInfo(appVersion: '0.8.0', build: 80099, coreVersion: 'v0.8.0', device: 'Pixel 7');

  @override
  Future<PhoneChecks> checks() async => phoneChecks;

  @override
  Future<void> batteryHintDone() async => calls.add('batteryHintDone');

  @override
  Future<bool> openVpnSettings() async {
    calls.add('openVpnSettings');
    return true;
  }

  @override
  Future<bool> openBatterySettings() async {
    calls.add('openBatterySettings');
    return true;
  }

  @override
  Future<bool> openUrl(String url) async {
    calls.add('openUrl $url');
    return true;
  }

  @override
  Future<String> pref(String key) async => prefs[key] ?? '';

  @override
  Future<void> setPref(String key, String value) async => prefs[key] = value;

  @override
  Stream<CoreEvent> get events => _events.stream;
}
