import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:san_vpn/core/vpn_api.dart';

import 'fake_api.dart';
import 'harness.dart';

void main() {
  testWidgets('Join: refuses text that is not an invite, then joins with the phone name', (tester) async {
    final api = FakeApi(joined: false);
    await pumpApp(tester, api);
    expect(find.text('Join a network'), findsOneWidget);
    // The phone's model as its name.
    expect(tester.widget<TextField>(find.byKey(const Key('label'))).controller!.text, 'Pixel 7');

    await tester.enterText(find.byKey(const Key('invite')), 'hello');
    await tester.tap(find.byKey(const Key('join')));
    await tester.pumpAndSettle();
    expect(find.text('An invite starts with sanvpn1_'), findsOneWidget);
    expect(api.calls, isEmpty);

    await tester.enterText(find.byKey(const Key('invite')), '  sanvpn1_abc  ');
    await tester.enterText(find.byKey(const Key('label')), 'San phone');
    await tester.tap(find.byKey(const Key('join')));
    await tester.pumpAndSettle();
    expect(api.calls, ['join sanvpn1_abc San phone']);
    expect(find.text('Off'), findsOneWidget); // the Connect screen
    expect(find.text('Connect'), findsOneWidget); // the bottom bar
  });

  testWidgets('Join: a scanned QR joins at once; a refused join shows why', (tester) async {
    final api = FakeApi(joined: false)..joinError = 'invite expired';
    final started = <String>[];
    await pumpApp(tester, api, onScanner: started.add);
    expect(started, isEmpty); // no camera until asked
    await tester.tap(find.byKey(const Key('scan-start')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('fake-scan')));
    await tester.pumpAndSettle();
    expect(api.calls, ['join sanvpn1_fromqr Pixel 7']);
    expect(find.byKey(const Key('join-error')), findsOneWidget);
    expect(find.textContaining('invite expired'), findsOneWidget);
  });

  testWidgets('Connect: what this phone is, the relay, traffic, split range, adb line', (tester) async {
    final copied = watchClipboard(tester);
    await pumpApp(tester, FakeApi());
    expect(find.text('Connected'), findsOneWidget);
    expect(find.text('Cloud Run · 4 of 5 members online'), findsOneWidget);
    expect(find.text('pixel.vpn · 10.77.0.5'), findsOneWidget);
    expect(find.text('Cloud Run · 38 ms'), findsOneWidget);
    expect(tester.widget<Text>(find.byKey(const Key('tx'))).data, '1,2 MB');
    expect(tester.widget<Text>(find.byKey(const Key('rx'))).data, '8,4 MB');
    expect(find.text('10.77.0.0/24'), findsOneWidget);
    await tester.tap(find.text('adb connect 10.77.0.5:5555'));
    await tester.pumpAndSettle();
    expect(copied, ['adb connect 10.77.0.5:5555']);
  });

  testWidgets('Connect: the toggle asks consent; a refusal says so', (tester) async {
    final api = FakeApi(state: 'stopped')..consent = false;
    await pumpApp(tester, api);
    expect(find.text('Off'), findsOneWidget);
    await tester.tap(find.byKey(const Key('power')));
    await tester.pumpAndSettle();
    expect(api.calls, ['connect']);
    expect(find.text('Android did not allow the VPN.'), findsOneWidget);

    api.consent = true;
    await tester.tap(find.byKey(const Key('power')));
    await tester.pump();
    expect(find.text('Connecting…'), findsOneWidget);
  });

  testWidgets('Connect: state events from the core update the screen', (tester) async {
    final api = FakeApi(state: 'stopped');
    final c = await pumpApp(tester, api);
    api.state = 'connected';
    api.emit('state', '{"state":"connected"}');
    await tester.pumpAndSettle();
    expect(find.text('Connected'), findsOneWidget);
    api.emit('traffic', '{"rx_bytes":2000,"tx_bytes":1000}');
    await tester.pumpAndSettle();
    expect(tester.widget<Text>(find.byKey(const Key('tx'))).data, '1,0 KB');
    expect(tester.widget<Text>(find.byKey(const Key('rx'))).data, '2,0 KB');
    await tester.tap(find.byKey(const Key('power')));
    await tester.pumpAndSettle();
    expect(api.calls.last, 'disconnect');
    expect(c.status.isUp, isFalse);
  });

  testWidgets('Connect: the battery hint shows once and is dismissed for good', (tester) async {
    final api = FakeApi()..phoneChecks = const PhoneChecks(batteryOptimized: true, batteryHintDone: false);
    await pumpApp(tester, api);
    expect(find.text('Keep San VPN running'), findsOneWidget);
    await tester.tap(find.text('Open settings'));
    await tester.pumpAndSettle();
    expect(api.calls, containsAllInOrder(['openBatterySettings', 'batteryHintDone']));
    expect(find.text('Keep San VPN running'), findsNothing);
  });

  testWidgets('Members: online dots, latency of awake members only, tap copies, ssh line', (tester) async {
    final copied = watchClipboard(tester);
    final api = FakeApi();
    await pumpApp(tester, api, tab: 1);
    expect(find.text('pixel (this phone)'), findsOneWidget);
    expect(find.text('10.77.0.1 · office.vpn · online · 12 ms'), findsOneWidget);
    expect(find.text('10.77.0.6 · laptop.vpn · last seen 2 h ago'), findsOneWidget);
    expect(api.calls.where((c) => c.startsWith('ping')), [
      'ping 10.77.0.1',
      'ping 10.77.0.2',
      'ping 10.77.0.4',
      'ping 10.77.0.3',
    ]);
    expect(find.text('ssh office.vpn'), findsOneWidget);

    await tester.tap(find.byKey(const Key('member-home')));
    await tester.pumpAndSettle();
    expect(copied, ['home.vpn']);
    expect(find.text('ssh home.vpn'), findsOneWidget);

    await tester.tap(find.byTooltip('SSH user'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).last, 'heris');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(find.text('ssh heris@home.vpn'), findsOneWidget);
    expect(api.prefs['ssh_user'], 'heris');
  });

  testWidgets('Members: with names off, a tap copies the IP', (tester) async {
    final copied = watchClipboard(tester);
    await pumpApp(tester, FakeApi()..dns = false, tab: 1);
    await tester.tap(find.byKey(const Key('member-office')));
    await tester.pumpAndSettle();
    expect(copied, ['10.77.0.1']);
  });

  testWidgets('Settings: Always-on, on demand, names, update, Private DNS, leave', (tester) async {
    final api = FakeApi()..phoneChecks = const PhoneChecks(namesBlocked: true, privateDnsHost: 'dns.google');
    await pumpApp(tester, api, tab: 2);
    expect(find.text('Update available: 0.8.1 (GitHub)'), findsOneWidget);
    expect(find.text('Private DNS is set to dns.google'), findsOneWidget);

    await tester.tap(find.byKey(const Key('always-on')));
    await tester.tap(find.byKey(const Key('on-demand')));
    await tester.pumpAndSettle();
    expect(api.calls, ['openVpnSettings', 'setIdle 300']);
    expect(find.text('5 min'), findsOneWidget);

    await tester.tap(find.text('Idle after'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('15 min'));
    await tester.pumpAndSettle();
    expect(api.calls.last, 'setIdle 900');

    await tester.tap(find.byKey(const Key('names')));
    await tester.pumpAndSettle();
    expect(api.calls.last, 'setDns false');
    expect(find.text('Private DNS is set to dns.google'), findsNothing); // only matters with names on

    await tester.tap(find.byKey(const Key('update')));
    expect(
      api.calls.last,
      'openUrl https://github.com/wargasipil/san_vpn/releases/download/v0.8.1/san_vpn-android.apk',
    );

    await tester.ensureVisible(find.byKey(const Key('leave')));
    await tester.tap(find.byKey(const Key('leave')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('leave-confirm')));
    await tester.pumpAndSettle();
    expect(api.calls.last, 'leave');
    expect(find.text('Join a network'), findsOneWidget);
  });
}
