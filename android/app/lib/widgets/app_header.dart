import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../theme.dart';

/// The top bar of every screen: the app mark and the screen's title.
class AppHeader extends StatelessWidget implements PreferredSizeWidget {
  const AppHeader(this.title, {super.key, this.actions = const []});
  final String title;
  final List<Widget> actions;

  @override
  Size get preferredSize => const Size.fromHeight(60);

  @override
  Widget build(BuildContext context) {
    return AppBar(
      toolbarHeight: 60,
      titleSpacing: 16,
      shape: const Border(bottom: BorderSide(color: Kit.border)),
      title: Row(
        children: [
          const AppMark(),
          const SizedBox(width: 12),
          Text(
            title,
            style: const TextStyle(fontSize: 19, fontWeight: FontWeight.w700, color: Kit.text),
          ),
        ],
      ),
      actions: [...actions, const SizedBox(width: 6)],
    );
  }
}

/// The app's mark: a shield on a dark rounded square.
class AppMark extends StatelessWidget {
  const AppMark({super.key, this.size = 32});
  final double size;

  @override
  Widget build(BuildContext context) => Container(
    width: size,
    height: size,
    decoration: BoxDecoration(color: Kit.text, borderRadius: BorderRadius.circular(size * 0.28)),
    child: Icon(LucideIcons.shieldCheck, color: Colors.white, size: size * 0.56),
  );
}
