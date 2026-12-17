import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../core/controller.dart';
import 'connect/connect_screen.dart';
import 'members/members_screen.dart';
import 'settings/settings_screen.dart';

/// The three screens of a member, with the bottom bar.
class Shell extends StatefulWidget {
  const Shell({super.key, required this.c, this.initialTab = 0, this.now});
  final VpnController c;
  final int initialTab;
  final DateTime Function()? now;

  @override
  State<Shell> createState() => _ShellState();
}

class _ShellState extends State<Shell> {
  late int _tab = widget.initialTab;

  @override
  Widget build(BuildContext context) {
    final c = widget.c;
    return Scaffold(
      body: switch (_tab) {
        1 => MembersScreen(c: c, now: widget.now),
        2 => SettingsScreen(c: c),
        _ => ConnectScreen(c: c),
      },
      bottomNavigationBar: DecoratedBox(
        decoration: const BoxDecoration(
          border: Border(top: BorderSide(color: Color(0xFFE4E4E7))),
        ),
        child: NavigationBar(
          height: 66,
          selectedIndex: _tab,
          onDestinationSelected: (i) => setState(() => _tab = i),
          destinations: const [
            NavigationDestination(icon: Icon(LucideIcons.power), label: 'Connect'),
            NavigationDestination(icon: Icon(LucideIcons.users), label: 'Members'),
            NavigationDestination(icon: Icon(LucideIcons.settings), label: 'Settings'),
          ],
        ),
      ),
    );
  }
}
