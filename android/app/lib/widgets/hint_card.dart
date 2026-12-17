import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../../../theme.dart';

/// A soft card with an icon, a line of text and buttons: the one-time
/// battery hint, the Private DNS warning.
class HintCard extends StatelessWidget {
  const HintCard({super.key, required this.title, required this.body, this.actions = const []});
  final String title;
  final String body;
  final List<Widget> actions;

  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.fromLTRB(14, 12, 14, 6),
    decoration: BoxDecoration(
      color: Kit.warningBg,
      borderRadius: BorderRadius.circular(Kit.radius),
      border: Border.all(color: const Color(0xFFFDE68A)),
    ),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            const Icon(LucideIcons.triangleAlert, size: 16, color: Kit.warning),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                title,
                style: const TextStyle(fontWeight: FontWeight.w600, color: Kit.text),
              ),
            ),
          ],
        ),
        const SizedBox(height: 4),
        Text(body, style: const TextStyle(color: Kit.muted, fontSize: 12.5)),
        if (actions.isNotEmpty) Row(mainAxisAlignment: MainAxisAlignment.end, children: actions),
      ],
    ),
  );
}
