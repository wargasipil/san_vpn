// The in-app update check: the newest san_vpn release on GitHub, and
// whether it is newer than this app.
import 'dart:convert';
import 'dart:io';

const releasesRepo = 'wargasipil/san_vpn';

class Release {
  const Release({required this.tag, required this.pageUrl, this.apkUrl});
  final String tag;
  final String pageUrl;

  /// The APK attached to the release, when there is one.
  final String? apkUrl;

  /// "v0.8.1" -> "0.8.1".
  String get version => tag.startsWith('v') ? tag.substring(1) : tag;
}

/// Reads the latest (non-prerelease) release from GitHub's API.
typedef ReleaseFetcher = Future<Release?> Function();

Future<Release?> fetchLatestRelease() async {
  final client = HttpClient()..connectionTimeout = const Duration(seconds: 10);
  try {
    final req = await client.getUrl(Uri.parse('https://api.github.com/repos/$releasesRepo/releases/latest'));
    req.headers.set(HttpHeaders.acceptHeader, 'application/vnd.github+json');
    req.headers.set(HttpHeaders.userAgentHeader, 'san_vpn-android');
    final resp = await req.close().timeout(const Duration(seconds: 15));
    final body = await resp.transform(utf8.decoder).join();
    if (resp.statusCode != 200) return null;
    return parseRelease(body);
  } finally {
    client.close(force: true);
  }
}

Release? parseRelease(String json) {
  final m = jsonDecode(json) as Map<String, dynamic>;
  final tag = m['tag_name'] as String?;
  if (tag == null) return null;
  String? apk;
  for (final a in (m['assets'] as List<dynamic>? ?? []).cast<Map<String, dynamic>>()) {
    final name = a['name'] as String? ?? '';
    if (name.endsWith('.apk')) apk = a['browser_download_url'] as String?;
  }
  return Release(
    tag: tag,
    pageUrl: m['html_url'] as String? ?? 'https://github.com/$releasesRepo/releases',
    apkUrl: apk,
  );
}

/// The numbers of "0.8.0", "v0.8.0-rc1" or "0.7.0-dev.202612180100": the
/// part after "-" is ignored, so a dev build of 0.7.0 is not offered 0.7.0.
List<int> versionParts(String v) {
  var s = v.trim();
  if (s.startsWith('v')) s = s.substring(1);
  s = s.split(RegExp(r'[-+]')).first;
  return [for (final p in s.split('.')) int.tryParse(p) ?? 0];
}

/// Whether latest is a newer version than current.
bool isNewer(String latest, String current) {
  final a = versionParts(latest), b = versionParts(current);
  for (var i = 0; i < 3; i++) {
    final x = i < a.length ? a[i] : 0, y = i < b.length ? b[i] : 0;
    if (x != y) return x > y;
  }
  return false;
}
