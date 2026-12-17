import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/controller.dart';
import '../../core/models.dart';
import '../../theme.dart';
import '../../widgets/app_header.dart';
import '../../widgets/code_line.dart';
import '../../widgets/section_card.dart';
import 'parts/member_row.dart';

/// Who is on the network, and the line to SSH into one of them (Termux,
/// JuiceSSH). A tap copies a member's address.
class MembersScreen extends StatefulWidget {
  const MembersScreen({super.key, required this.c, this.now});
  final VpnController c;

  /// The clock for "last seen"; tests pin it.
  final DateTime Function()? now;

  @override
  State<MembersScreen> createState() => _MembersScreenState();
}

class _MembersScreenState extends State<MembersScreen> {
  Member? _picked;

  @override
  void initState() {
    super.initState();
    if (widget.c.status.isUp) widget.c.refreshMembers();
  }

  String _address(Member m) => widget.c.profile?.dns == false ? m.ip : m.fqdn;

  Member? get _sshTarget {
    final others = widget.c.members.where((m) => !m.self);
    return _picked ?? others.where((m) => m.online).firstOrNull ?? others.firstOrNull;
  }

  Future<void> _editUser() async {
    final ctl = TextEditingController(text: widget.c.sshUser);
    final user = await showDialog<String>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('SSH user'),
        content: TextField(
          controller: ctl,
          autofocus: true,
          decoration: const InputDecoration(hintText: 'e.g. heris'),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
          TextButton(onPressed: () => Navigator.pop(context, ctl.text.trim()), child: const Text('Save')),
        ],
      ),
    );
    if (user != null) await widget.c.setSshUser(user);
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.c;
    final now = (widget.now ?? DateTime.now)();
    final target = _sshTarget;
    return Scaffold(
      appBar: AppHeader(
        'Members',
        actions: [
          IconButton(
            key: const Key('refresh'),
            tooltip: 'Refresh',
            icon: const Icon(LucideIcons.refreshCw, color: Kit.brand, size: 20),
            onPressed: c.status.isUp ? c.refreshMembers : null,
          ),
        ],
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 24),
        children: [
          if (!c.status.isUp)
            const _Empty('Connect to see who is online.')
          else if (c.members.isEmpty)
            const _Empty('Waiting for the member list…')
          else
            SectionCard(
              children: [
                for (final m in c.members)
                  MemberRow(
                    m: m,
                    address: _address(m),
                    latencyMs: c.latency[m.ip],
                    now: now,
                    onTap: m.self ? null : () => setState(() => _picked = m),
                  ),
              ],
            ),
          if (target != null) ...[
            const SectionLabel('SSH'),
            Row(
              children: [
                Expanded(
                  child: CodeLine(
                    c.sshUser.isEmpty ? 'ssh ${_address(target)}' : 'ssh ${c.sshUser}@${_address(target)}',
                  ),
                ),
                IconButton(
                  tooltip: 'SSH user',
                  icon: const Icon(LucideIcons.userPen, size: 18, color: Kit.brand),
                  onPressed: _editUser,
                ),
              ],
            ),
            const Padding(
              padding: EdgeInsets.fromLTRB(4, 8, 4, 0),
              child: Text(
                'Tap a member to pick it, then paste the line in Termux or JuiceSSH.',
                style: TextStyle(color: Kit.muted, fontSize: 12),
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _Empty extends StatelessWidget {
  const _Empty(this.text);
  final String text;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 48),
    child: Column(
      children: [
        const Icon(LucideIcons.users, size: 36, color: Kit.brand),
        const SizedBox(height: 10),
        Text(text, style: const TextStyle(color: Kit.muted)),
      ],
    ),
  );
}
