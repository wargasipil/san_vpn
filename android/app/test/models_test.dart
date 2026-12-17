import 'package:flutter_test/flutter_test.dart';
import 'package:san_vpn/core/models.dart';
import 'package:san_vpn/core/update_check.dart';

import 'fake_api.dart';

void main() {
  test('profile, status and members from the core JSON', () {
    final p = Profile.parse(FakeApi().profileJson)!;
    expect(p.fqdn, 'pixel.vpn');
    expect(p.network, '10.77.0.0/24');
    expect(p.networkName, 'Cloud Run');
    expect(Profile.parse(''), isNull);

    final s = VpnStatus.parse('{"state":"asleep","members":5,"online":4,"rx_bytes":1,"tx_bytes":2}');
    expect(s.state, VpnState.asleep);
    expect(s.isUp, isTrue);
    expect(VpnStatus.parse('{"state":"weird"}').state, VpnState.stopped);

    final ms = Member.parseList(FakeApi.membersJson);
    expect(ms.first.self, isTrue);
    expect(ms.last.online, isFalse);
    expect(ms.last.lastHandshake, DateTime.utc(2026, 12, 17, 8));
  });

  test('labels', () {
    expect(relayLabel('https://relay.example.com:8443'), 'relay.example.com');
    expect(formatBytes(999), '999 B');
    expect(formatBytes(1200000), '1,2 MB');
    expect(formatBytes(8400000), '8,4 MB');
    expect(formatBytes(150000000), '150 MB');
    final now = DateTime.utc(2026, 12, 17, 10);
    expect(lastSeen(DateTime.utc(2026, 12, 17, 8), now), 'last seen 2 h ago');
    expect(lastSeen(DateTime.utc(2026, 12, 17, 9, 55), now), 'last seen 5 min ago');
    expect(lastSeen(null, now), 'never seen');
  });

  test('update check compares versions, ignoring dev and rc suffixes', () {
    expect(isNewer('0.8.1', '0.8.0'), isTrue);
    expect(isNewer('v0.10.0', '0.9.9'), isTrue);
    expect(isNewer('0.8.0', '0.8.0'), isFalse);
    expect(isNewer('0.7.0', '0.7.0-dev.202612180100'), isFalse);
    expect(isNewer('0.8.0', '0.7.0-dev.202612180100'), isTrue);
    expect(isNewer('0.7.9', '0.8.0'), isFalse);

    final r = parseRelease(
      '{"tag_name":"v0.8.1","html_url":"https://github.com/wargasipil/san_vpn/releases/tag/v0.8.1",'
      '"assets":[{"name":"SHA256SUMS","browser_download_url":"https://x/SHA256SUMS"},'
      '{"name":"san_vpn-android.apk","browser_download_url":"https://x/san_vpn-android.apk"}]}',
    )!;
    expect(r.version, '0.8.1');
    expect(r.apkUrl, 'https://x/san_vpn-android.apk');
  });
}
