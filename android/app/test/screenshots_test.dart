// Screenshots of the four screens without an emulator: golden files
// rendered with real fonts (Roboto from the Flutter SDK, the Lucide icon
// font from its package). Refresh them with
//   docker compose -f android/compose.yaml run --rm builder screens
// and look at test/goldens/*.png.
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:san_vpn/core/vpn_api.dart';

import 'fake_api.dart';
import 'harness.dart';

Future<void> loadFonts() async {
  final manifest = jsonDecode(await rootBundle.loadString('FontManifest.json')) as List<dynamic>;
  for (final f in manifest.cast<Map<String, dynamic>>()) {
    final loader = FontLoader(f['family'] as String);
    for (final font in (f['fonts'] as List<dynamic>).cast<Map<String, dynamic>>()) {
      loader.addFont(rootBundle.load(font['asset'] as String));
    }
    await loader.load();
  }
  final sdk = Platform.environment['FLUTTER_ROOT'] ?? '/opt/flutter';
  final dir = '$sdk/bin/cache/artifacts/material_fonts';
  Future<ByteData> file(String name) async => ByteData.sublistView(await File('$dir/$name').readAsBytes());
  final roboto = FontLoader('Roboto');
  for (final w in ['Regular', 'Medium', 'Bold']) {
    roboto.addFont(file('Roboto-$w.ttf'));
  }
  await roboto.load();
  // No monospace font ships with the SDK; a condensed face stands in.
  await (FontLoader('monospace')..addFont(file('RobotoCondensed-Regular.ttf'))).load();
}

Future<void> shot(WidgetTester tester, FakeApi api, String name, {int tab = 0}) async {
  await pumpApp(tester, api, tab: tab);
  await expectLater(find.byType(MaterialApp), matchesGoldenFile('goldens/$name.png'));
}

void main() {
  setUpAll(loadFonts);

  testWidgets('join', (tester) => shot(tester, FakeApi(joined: false), 'join'));
  testWidgets('connect', (tester) => shot(tester, FakeApi(), 'connect'));
  testWidgets('members', (tester) => shot(tester, FakeApi(), 'members', tab: 1));
  testWidgets('settings', (tester) => shot(tester, FakeApi()..phoneChecks = const PhoneChecks(), 'settings', tab: 2));
}
