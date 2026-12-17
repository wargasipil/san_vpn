import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/controller.dart';
import '../../core/models.dart';
import '../../theme.dart';
import '../../widgets/app_header.dart';
import '../../widgets/code_line.dart';
import '../../widgets/hint_card.dart';
import '../../widgets/section_card.dart';
import 'parts/power_button.dart';

/// One big toggle, what this phone is on the network, and the adb line
/// for wireless debugging over the VPN.
class ConnectScreen extends StatelessWidget {
  const ConnectScreen({super.key, required this.c});
  final VpnController c;

  @override
  Widget build(BuildContext context) {
    final p = c.profile!;
    final s = c.status;
    final relay = c.relayMs != null ? '${relayLabel(p.relay)} · ${c.relayMs} ms' : relayLabel(p.relay);
    final subtitle = s.isUp
        ? '${p.networkName} · ${s.online} of ${s.members} member${s.members == 1 ? '' : 's'} online'
        : 'Tap to connect to ${p.networkName}';
    return Scaffold(
      appBar: const AppHeader('san_vpn'),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 26, 16, 24),
        children: [
          Center(
            child: PowerButton(state: s.state, onPressed: c.busy ? null : c.toggle),
          ),
          const SizedBox(height: 16),
          Text(
            stateTitle(s.state),
            key: const Key('state'),
            textAlign: TextAlign.center,
            style: const TextStyle(fontSize: 20, fontWeight: FontWeight.w700, color: Kit.text),
          ),
          const SizedBox(height: 4),
          Text(
            subtitle,
            textAlign: TextAlign.center,
            style: const TextStyle(color: Kit.muted, fontSize: 13),
          ),
          if (s.error.isNotEmpty && s.state != VpnState.connected)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Text(
                s.error,
                textAlign: TextAlign.center,
                style: const TextStyle(color: Kit.danger, fontSize: 12.5),
              ),
            ),
          const SizedBox(height: 20),
          if (c.showBatteryHint) ...[
            HintCard(
              title: 'Keep San VPN running',
              body:
                  'This phone may stop apps in the background to save battery. '
                  'Let San VPN run unrestricted so the tunnel stays up.',
              actions: [
                TextButton(onPressed: () => c.dismissBatteryHint(), child: const Text('Not now')),
                TextButton(onPressed: () => c.dismissBatteryHint(open: true), child: const Text('Open settings')),
              ],
            ),
            const SizedBox(height: 14),
          ],
          SectionCard(
            children: [
              KeyValueRow('This phone', '${p.fqdn} · ${p.ip}'),
              KeyValueRow('Relay', relay),
              KeyValueRow(
                'Traffic',
                '',
                child: _Traffic(tx: s.txBytes, rx: s.rxBytes),
              ),
              KeyValueRow('Only VPN traffic', p.network),
            ],
          ),
          const SectionLabel('Wireless debugging'),
          CodeLine('adb connect ${p.ip}:5555'),
          const Padding(
            padding: EdgeInsets.fromLTRB(4, 8, 4, 0),
            child: Text(
              'Port from Developer options › Wireless debugging (or 5555 after adb tcpip 5555).',
              style: TextStyle(color: Kit.muted, fontSize: 12),
            ),
          ),
        ],
      ),
    );
  }
}

/// Sent and received, with Lucide arrows (no text glyphs).
class _Traffic extends StatelessWidget {
  const _Traffic({required this.tx, required this.rx});
  final int tx;
  final int rx;

  @override
  Widget build(BuildContext context) => Row(
    mainAxisSize: MainAxisSize.min,
    children: [
      const Icon(LucideIcons.arrowUp, size: 14, color: Kit.brand, semanticLabel: 'sent'),
      Text(formatBytes(tx), key: const Key('tx'), style: KeyValueRow.valueStyle),
      const SizedBox(width: 10),
      const Icon(LucideIcons.arrowDown, size: 14, color: Kit.brand, semanticLabel: 'received'),
      Text(formatBytes(rx), key: const Key('rx'), style: KeyValueRow.valueStyle),
    ],
  );
}
