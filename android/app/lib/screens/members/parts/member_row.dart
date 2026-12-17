import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/models.dart';
import '../../../theme.dart';
import '../../../widgets/code_line.dart';

/// One member: online dot, device icon, name, then ip · name.vpn · state.
/// A tap copies the address to use (the name with names on, else the IP).
class MemberRow extends StatelessWidget {
  const MemberRow({super.key, required this.m, required this.address, this.latencyMs, required this.now, this.onTap});
  final Member m;
  final String address;
  final int? latencyMs;
  final DateTime now;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final dot = m.self
        ? Kit.brand
        : m.online
        ? Kit.online
        : m.asleep
        ? const Color(0xFFF59E0B)
        : Kit.offline;
    final state = m.self
        ? 'you'
        : m.online
        ? (latencyMs != null ? 'online · $latencyMs ms' : 'online')
        : m.asleep
        ? 'asleep · wakes when called'
        : lastSeen(m.lastHandshake, now);
    return InkWell(
      key: Key('member-${m.name}'),
      onTap: () {
        onTap?.call();
        copyText(context, address);
      },
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 11),
        child: Row(
          children: [
            Container(
              width: 8,
              height: 8,
              decoration: BoxDecoration(color: dot, shape: BoxShape.circle),
            ),
            const SizedBox(width: 12),
            Icon(deviceIcon(m.name, self: m.self), size: 20, color: Kit.brand),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    m.self ? '${m.name} (this phone)' : m.name,
                    style: const TextStyle(fontWeight: FontWeight.w600, color: Kit.text, fontSize: 14.5),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    '${m.ip} · ${m.fqdn} · $state',
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(color: Kit.muted, fontSize: 12),
                  ),
                ],
              ),
            ),
            const Icon(LucideIcons.copy, size: 16, color: Kit.brand),
          ],
        ),
      ),
    );
  }
}

/// A guess at the device from its name, for the icon only.
IconData deviceIcon(String name, {bool self = false}) {
  final n = name.toLowerCase();
  if (self || RegExp(r'phone|pixel|galaxy|android|redmi|xiaomi|oppo|vivo').hasMatch(n)) {
    return LucideIcons.smartphone;
  }
  if (RegExp(r'laptop|notebook|book').hasMatch(n)) return LucideIcons.laptop;
  if (RegExp(r'vps|server|srv|cloud|relay').hasMatch(n)) return LucideIcons.server;
  if (RegExp(r'pi|build|nas|box').hasMatch(n)) return LucideIcons.cpu;
  return LucideIcons.monitor;
}
