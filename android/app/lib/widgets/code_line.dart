import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../theme.dart';

/// Copies text and says so.
Future<void> copyText(BuildContext context, String text, {String? what}) async {
  await Clipboard.setData(ClipboardData(text: text));
  if (!context.mounted) return;
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text('Copied ${what ?? text}'), duration: const Duration(seconds: 2)));
}

/// A dark one-line command (adb connect ..., ssh ...) with a copy button.
class CodeLine extends StatelessWidget {
  const CodeLine(this.text, {super.key});
  final String text;

  @override
  Widget build(BuildContext context) {
    return Material(
      color: Kit.code,
      borderRadius: BorderRadius.circular(8),
      child: InkWell(
        borderRadius: BorderRadius.circular(8),
        onTap: () => copyText(context, text),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(12, 10, 8, 10),
          child: Row(
            children: [
              Expanded(
                child: Text(
                  text,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(color: Colors.white, fontFamily: Kit.mono, fontSize: 13),
                ),
              ),
              const Icon(LucideIcons.copy, size: 16, color: Color(0xFFA5B4FC), semanticLabel: 'Copy'),
            ],
          ),
        ),
      ),
    );
  }
}
