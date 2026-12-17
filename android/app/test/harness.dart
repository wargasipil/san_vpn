import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:san_vpn/app.dart';
import 'package:san_vpn/core/controller.dart';
import 'package:san_vpn/core/update_check.dart';

import 'fake_api.dart';

/// The clock of every test: "last seen" reads against it.
final now = DateTime.utc(2026, 12, 17, 10);

/// A phone-sized screen: 412 x 915 logical pixels, as a Pixel 7.
void phoneScreen(WidgetTester tester) {
  tester.view.physicalSize = const Size(824, 1830);
  tester.view.devicePixelRatio = 2;
  addTearDown(tester.view.reset);
}

Future<VpnController> pumpApp(WidgetTester tester, FakeApi api, {int tab = 0, ValueChanged<String>? onScanner}) async {
  phoneScreen(tester);
  final c = VpnController(
    api,
    poll: null,
    fetchRelease: () async => const Release(
      tag: 'v0.8.1',
      pageUrl: 'https://github.com/wargasipil/san_vpn/releases/tag/v0.8.1',
      apkUrl: 'https://github.com/wargasipil/san_vpn/releases/download/v0.8.1/san_vpn-android.apk',
    ),
  );
  await c.start();
  await tester.pumpWidget(
    SanVpnApp(
      c: c,
      initialTab: tab,
      now: () => now,
      scanner: (context, onCode) {
        onScanner?.call('started');
        return TextButton(
          key: const Key('fake-scan'),
          onPressed: () => onCode('sanvpn1_fromqr'),
          child: const Text('fake camera'),
        );
      },
    ),
  );
  await tester.pumpAndSettle();
  return c;
}

/// Records what the app puts on the clipboard.
List<String> watchClipboard(WidgetTester tester) {
  final copied = <String>[];
  tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
    if (call.method == 'Clipboard.setData') copied.add((call.arguments as Map)['text'] as String);
    return null;
  });
  return copied;
}
