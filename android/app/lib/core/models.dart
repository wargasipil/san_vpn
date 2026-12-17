// The core's JSON (mobile/*.go in the repository) as Dart objects.
import 'dart:convert';

/// The membership: Mobile.profile / Mobile.join.
class Profile {
  const Profile({
    required this.name,
    required this.fqdn,
    required this.ip,
    required this.network,
    required this.relay,
    required this.dns,
    required this.idleSeconds,
    this.label = '',
    this.domain = 'vpn',
    this.joined,
  });

  final String name;
  final String label;
  final String fqdn;
  final String ip;
  final String network;
  final String relay;
  final String domain;
  final bool dns;
  final int idleSeconds;
  final DateTime? joined;

  /// The network's name: the relay's host without its scheme and port.
  String get networkName => relayLabel(relay);

  static Profile? parse(String json) {
    if (json.trim().isEmpty) return null;
    final m = jsonDecode(json) as Map<String, dynamic>;
    return Profile(
      name: m['name'] as String? ?? '',
      label: m['label'] as String? ?? '',
      fqdn: m['fqdn'] as String? ?? '',
      ip: m['ip'] as String? ?? '',
      network: m['network'] as String? ?? '',
      relay: m['relay'] as String? ?? '',
      domain: m['domain'] as String? ?? 'vpn',
      dns: m['dns'] as bool? ?? true,
      idleSeconds: (m['idle_seconds'] as num?)?.toInt() ?? 0,
      joined: DateTime.tryParse(m['joined'] as String? ?? ''),
    );
  }

  Profile copyWith({bool? dns, int? idleSeconds}) => Profile(
    name: name,
    label: label,
    fqdn: fqdn,
    ip: ip,
    network: network,
    relay: relay,
    domain: domain,
    dns: dns ?? this.dns,
    idleSeconds: idleSeconds ?? this.idleSeconds,
    joined: joined,
  );
}

/// The connection's state names (mobile.State*).
enum VpnState { stopped, connecting, connected, asleep, disconnected }

VpnState parseState(String? s) => VpnState.values.firstWhere((v) => v.name == s, orElse: () => VpnState.stopped);

/// Mobile.status.
class VpnStatus {
  const VpnStatus({
    this.state = VpnState.stopped,
    this.error = '',
    this.members = 0,
    this.online = 0,
    this.rxBytes = 0,
    this.txBytes = 0,
  });

  final VpnState state;
  final String error;
  final int members;
  final int online;
  final int rxBytes;
  final int txBytes;

  /// On: the tunnel exists, whatever the relay connection is doing.
  bool get isUp => state != VpnState.stopped;

  static VpnStatus parse(String json) {
    final m = jsonDecode(json) as Map<String, dynamic>;
    return VpnStatus(
      state: parseState(m['state'] as String?),
      error: m['error'] as String? ?? '',
      members: (m['members'] as num?)?.toInt() ?? 0,
      online: (m['online'] as num?)?.toInt() ?? 0,
      rxBytes: (m['rx_bytes'] as num?)?.toInt() ?? 0,
      txBytes: (m['tx_bytes'] as num?)?.toInt() ?? 0,
    );
  }

  VpnStatus copyWith({VpnState? state, String? error, int? rxBytes, int? txBytes}) => VpnStatus(
    state: state ?? this.state,
    error: error ?? this.error,
    members: members,
    online: online,
    rxBytes: rxBytes ?? this.rxBytes,
    txBytes: txBytes ?? this.txBytes,
  );
}

/// One entry of Mobile.members (this phone first).
class Member {
  const Member({
    required this.name,
    required this.fqdn,
    required this.ip,
    this.self = false,
    this.online = false,
    this.asleep = false,
    this.lastHandshake,
  });

  final String name;
  final String fqdn;
  final String ip;
  final bool self;
  final bool online;
  final bool asleep;
  final DateTime? lastHandshake;

  static List<Member> parseList(String json) {
    final list = jsonDecode(json) as List<dynamic>;
    return [
      for (final e in list.cast<Map<String, dynamic>>())
        Member(
          name: e['name'] as String? ?? '',
          fqdn: e['fqdn'] as String? ?? '',
          ip: e['ip'] as String? ?? '',
          self: e['self'] as bool? ?? false,
          online: e['online'] as bool? ?? false,
          asleep: e['asleep'] as bool? ?? false,
          lastHandshake: DateTime.tryParse(e['last_handshake'] as String? ?? ''),
        ),
    ];
  }
}

/// "https://sanvpn-abc.a.run.app" -> "Cloud Run"; any other relay by host.
String relayLabel(String url) {
  final host = Uri.tryParse(url)?.host ?? url;
  if (host.endsWith('.run.app')) return 'Cloud Run';
  return host.isEmpty ? url : host;
}

/// 1234567 -> "1,2 MB" (decimal comma, as San's phone shows numbers).
String formatBytes(int n) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  var v = n.toDouble();
  var i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  final s = i == 0 || v >= 100 ? v.round().toString() : v.toStringAsFixed(1).replaceAll('.', ',');
  return '$s ${units[i]}';
}

/// "last seen 2 h ago" for an offline member.
String lastSeen(DateTime? t, DateTime now) {
  if (t == null || t.year < 2000) return 'never seen';
  final d = now.difference(t);
  if (d.inMinutes < 1) return 'last seen just now';
  if (d.inHours < 1) return 'last seen ${d.inMinutes} min ago';
  if (d.inDays < 1) return 'last seen ${d.inHours} h ago';
  return 'last seen ${d.inDays} d ago';
}
