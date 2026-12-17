import 'package:material_ui/material_ui.dart';

import '../theme.dart';

/// A white rounded card of rows with hairlines between them.
class SectionCard extends StatelessWidget {
  const SectionCard({super.key, required this.children, this.padding = const EdgeInsets.symmetric(horizontal: 14)});
  final List<Widget> children;
  final EdgeInsets padding;

  @override
  Widget build(BuildContext context) {
    final rows = <Widget>[];
    for (var i = 0; i < children.length; i++) {
      if (i > 0) rows.add(const Divider(height: 1, thickness: 1, color: Kit.border));
      rows.add(children[i]);
    }
    return Container(
      decoration: BoxDecoration(
        color: Kit.surface,
        borderRadius: BorderRadius.circular(Kit.radius),
        border: Border.all(color: Kit.border),
      ),
      padding: padding,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: rows),
    );
  }
}

/// A small grey caps heading above a card ("WIRELESS DEBUGGING").
class SectionLabel extends StatelessWidget {
  const SectionLabel(this.text, {super.key});
  final String text;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(4, 18, 4, 8),
    child: Text(
      text.toUpperCase(),
      style: const TextStyle(fontSize: 11.5, letterSpacing: 0.6, fontWeight: FontWeight.w600, color: Kit.muted),
    ),
  );
}

/// A label on the left, a value (or any widget) on the right.
class KeyValueRow extends StatelessWidget {
  const KeyValueRow(this.label, this.value, {super.key, this.mono = false, this.child});
  final String label;
  final String value;
  final bool mono;
  final Widget? child;

  static const valueStyle = TextStyle(color: Kit.text, fontSize: 13.5, fontWeight: FontWeight.w600);

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 11),
    child: Row(
      children: [
        Text(label, style: const TextStyle(color: Kit.muted, fontSize: 13.5)),
        const SizedBox(width: 12),
        Expanded(
          child: child != null
              ? Align(alignment: Alignment.centerRight, child: child)
              : Text(
                  value,
                  textAlign: TextAlign.right,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: Kit.text,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w600,
                    fontFamily: mono ? Kit.mono : null,
                  ),
                ),
        ),
      ],
    ),
  );
}
