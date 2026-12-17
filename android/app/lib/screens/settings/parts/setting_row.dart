import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../../../theme.dart';

/// A settings row: title, a muted line under it, and something on the right.
class SettingRow extends StatelessWidget {
  const SettingRow({super.key, required this.title, this.subtitle, this.trailing, this.onTap, this.enabled = true});
  final String title;
  final String? subtitle;
  final Widget? trailing;
  final VoidCallback? onTap;
  final bool enabled;

  @override
  Widget build(BuildContext context) => InkWell(
    onTap: enabled ? onTap : null,
    child: Opacity(
      opacity: enabled ? 1 : 0.45,
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 11),
        child: Row(
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    title,
                    style: const TextStyle(fontWeight: FontWeight.w600, color: Kit.text, fontSize: 14.5),
                  ),
                  if (subtitle != null) ...[
                    const SizedBox(height: 2),
                    Text(subtitle!, style: const TextStyle(color: Kit.muted, fontSize: 12)),
                  ],
                ],
              ),
            ),
            if (trailing != null) ...[const SizedBox(width: 10), trailing!],
          ],
        ),
      ),
    ),
  );
}

/// On demand's idle times, in seconds (the core's minimum is 30 s).
const idleChoices = [60, 120, 300, 900, 1800];

String idleLabel(int seconds) => seconds % 60 == 0 ? '${seconds ~/ 60} min' : '$seconds s';

Future<int?> pickIdle(BuildContext context, int current) => showModalBottomSheet<int>(
  context: context,
  builder: (context) => SafeArea(
    child: Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        const Padding(
          padding: EdgeInsets.all(16),
          child: Text('Close the relay connection after', style: TextStyle(fontWeight: FontWeight.w600)),
        ),
        for (final s in idleChoices)
          ListTile(
            title: Text(idleLabel(s)),
            trailing: s == current ? const Icon(LucideIcons.check, color: Kit.brand) : null,
            onTap: () => Navigator.pop(context, s),
          ),
      ],
    ),
  ),
);

Future<bool> confirmLeave(BuildContext context) async =>
    await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Leave the network?'),
        content: const Text(
          'This phone forgets its membership and its key. Joining again needs a new invite; '
          'the relay lists the phone until its owner runs san_vpn relay remove.',
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('Cancel')),
          TextButton(
            key: const Key('leave-confirm'),
            onPressed: () => Navigator.pop(context, true),
            style: TextButton.styleFrom(foregroundColor: Kit.danger),
            child: const Text('Leave'),
          ),
        ],
      ),
    ) ??
    false;
