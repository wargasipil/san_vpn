import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/controller.dart';
import '../../core/models.dart';
import '../../theme.dart';
import '../../widgets/app_header.dart';
import '../../widgets/hint_card.dart';
import '../../widgets/section_card.dart';
import 'parts/setting_row.dart';

/// Always-on (Android's own setting), on demand, names, version and update,
/// and leaving the network.
class SettingsScreen extends StatelessWidget {
  const SettingsScreen({super.key, required this.c});
  final VpnController c;

  static const _defaultIdle = 300;

  @override
  Widget build(BuildContext context) {
    final p = c.profile!;
    final onDemand = p.idleSeconds > 0;
    final idle = onDemand ? p.idleSeconds : _defaultIdle;
    final restarts = c.status.isUp ? ' Applies now: the tunnel reconnects.' : '';
    return Scaffold(
      appBar: const AppHeader('Settings'),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 24),
        children: [
          SectionCard(
            children: [
              SettingRow(
                key: const Key('always-on'),
                title: 'Always-on',
                subtitle: 'connect at boot and after the network changes (Android setting)',
                trailing: const Icon(LucideIcons.externalLink, size: 18, color: Kit.brand),
                onTap: c.api.openVpnSettings,
              ),
              SettingRow(
                title: 'On demand',
                subtitle: 'close the relay connection when idle, wake on traffic.$restarts',
                trailing: Switch(
                  key: const Key('on-demand'),
                  value: onDemand,
                  onChanged: c.busy ? null : (on) => c.setIdle(on ? idle : 0),
                ),
              ),
              SettingRow(
                title: 'Idle after',
                subtitle: 'with On demand',
                enabled: onDemand,
                trailing: Text(
                  idleLabel(idle),
                  style: const TextStyle(fontWeight: FontWeight.w600, color: Kit.text),
                ),
                onTap: () async {
                  final s = await pickIdle(context, idle);
                  if (s != null) await c.setIdle(s);
                },
              ),
              SettingRow(
                title: 'Names (DNS)',
                subtitle: 'resolve ${_example(c)}.${p.domain} on this phone',
                trailing: Switch(key: const Key('names'), value: p.dns, onChanged: c.busy ? null : c.setDns),
              ),
            ],
          ),
          if (p.dns && c.checks.namesBlocked) ...[
            const SizedBox(height: 12),
            HintCard(
              title: 'Private DNS is set to ${c.checks.privateDnsHost}',
              body:
                  'With a Private DNS hostname, Android sends every lookup there, so names like '
                  '${_example(c)}.${p.domain} do not resolve. Set Settings › Network › Private DNS to '
                  'Automatic or Off, or use the members\' addresses.',
            ),
          ],
          const SizedBox(height: 14),
          SectionCard(
            children: [
              _VersionRow(c: c),
              SettingRow(title: 'Network', subtitle: '${relayLabel(p.relay)} · ${p.network}${_joined(p)}'),
            ],
          ),
          const SizedBox(height: 14),
          OutlinedButton.icon(
            key: const Key('leave'),
            style: OutlinedButton.styleFrom(
              foregroundColor: Kit.danger,
              backgroundColor: Kit.surface,
              minimumSize: const Size.fromHeight(46),
              side: const BorderSide(color: Kit.border),
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
            ),
            onPressed: c.busy
                ? null
                : () async {
                    if (await confirmLeave(context)) await c.leave();
                  },
            icon: const Icon(LucideIcons.logOut, size: 18),
            label: const Text('Leave network', style: TextStyle(fontWeight: FontWeight.w600)),
          ),
        ],
      ),
    );
  }

  static String _example(VpnController c) => c.members.where((m) => !m.self).firstOrNull?.name ?? 'office';

  static String _joined(Profile p) {
    final j = p.joined;
    if (j == null) return '';
    const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
    final l = j.toLocal();
    return ' · joined ${l.day} ${months[l.month - 1]}';
  }
}

class _VersionRow extends StatelessWidget {
  const _VersionRow({required this.c});
  final VpnController c;

  @override
  Widget build(BuildContext context) {
    final v = c.info.appVersion.isEmpty ? 'dev' : c.info.appVersion;
    final (String sub, Widget action) = switch (c.update) {
      UpdateCheck.available => (
        'Update available: ${c.release!.version} (GitHub)',
        TextButton(key: const Key('update'), onPressed: c.openUpdate, child: const Text('Update')),
      ),
      UpdateCheck.checking => (
        'Checking GitHub…',
        const SizedBox.square(dimension: 18, child: CircularProgressIndicator(strokeWidth: 2)),
      ),
      UpdateCheck.upToDate => ('Up to date', TextButton(onPressed: c.checkUpdate, child: const Text('Check'))),
      UpdateCheck.failed => (
        'Could not reach GitHub',
        TextButton(onPressed: c.checkUpdate, child: const Text('Retry')),
      ),
      UpdateCheck.idle => (
        'core ${c.info.coreVersion}',
        TextButton(key: const Key('check-update'), onPressed: c.checkUpdate, child: const Text('Check for update')),
      ),
    };
    return SettingRow(title: 'Version $v', subtitle: sub, trailing: action);
  }
}
