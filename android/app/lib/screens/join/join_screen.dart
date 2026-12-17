import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/controller.dart';
import '../../theme.dart';
import '../../widgets/app_header.dart';
import 'parts/scan_box.dart';

/// The first screen: scan the QR of `san_vpn relay invite <name> --qr` (or
/// paste its text), name the phone, join.
class JoinScreen extends StatefulWidget {
  const JoinScreen({super.key, required this.c, this.scanner = cameraScanner});
  final VpnController c;
  final ScannerBuilder scanner;

  @override
  State<JoinScreen> createState() => _JoinScreenState();
}

const invitePrefix = 'sanvpn1_';

class _JoinScreenState extends State<JoinScreen> {
  final _invite = TextEditingController();
  late final _name = TextEditingController(text: widget.c.info.device);
  String? _error;

  @override
  void dispose() {
    _invite.dispose();
    _name.dispose();
    super.dispose();
  }

  Future<void> _join() async {
    final text = _invite.text.trim();
    if (!text.startsWith(invitePrefix)) {
      setState(() => _error = 'An invite starts with $invitePrefix');
      return;
    }
    setState(() => _error = null);
    final ok = await widget.c.join(text, _name.text);
    if (!ok && mounted) setState(() => _error = widget.c.takeMessage());
  }

  void _scanned(String code) {
    if (!code.startsWith(invitePrefix) || widget.c.busy) return;
    _invite.text = code;
    _join();
  }

  Future<void> _paste() async {
    final d = await Clipboard.getData(Clipboard.kTextPlain);
    if (d?.text != null) setState(() => _invite.text = d!.text!.trim());
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: const AppHeader('Join a network'),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 24),
        children: [
          ScanBox(onCode: _scanned, scanner: widget.scanner),
          const _OrDivider(),
          TextField(
            key: const Key('invite'),
            controller: _invite,
            decoration: InputDecoration(
              hintText: 'Paste invite code ($invitePrefix...)',
              prefixIcon: const Icon(LucideIcons.clipboard, size: 18, color: Kit.brand),
              suffixIcon: IconButton(
                tooltip: 'Paste',
                icon: const Icon(LucideIcons.clipboardPaste, size: 18, color: Kit.brand),
                onPressed: _paste,
              ),
            ),
            style: const TextStyle(fontFamily: Kit.mono, fontSize: 13),
            onSubmitted: (_) => _join(),
          ),
          const SizedBox(height: 12),
          TextField(
            key: const Key('label'),
            controller: _name,
            decoration: const InputDecoration(
              hintText: 'Phone name',
              prefixIcon: Icon(LucideIcons.smartphone, size: 18, color: Kit.brand),
              suffixText: "this phone's name",
              suffixStyle: TextStyle(color: Kit.muted, fontSize: 12),
            ),
          ),
          if (_error != null)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: Text(
                _error!,
                key: const Key('join-error'),
                style: const TextStyle(color: Kit.danger, fontSize: 13),
              ),
            ),
          const SizedBox(height: 16),
          ListenableBuilder(
            listenable: widget.c,
            builder: (context, _) => FilledButton.icon(
              key: const Key('join'),
              onPressed: widget.c.busy ? null : _join,
              icon: widget.c.busy
                  ? const SizedBox.square(
                      dimension: 16,
                      child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                    )
                  : const Icon(LucideIcons.logIn, size: 18),
              label: const Text('Join', style: TextStyle(fontWeight: FontWeight.w600, fontSize: 15)),
            ),
          ),
          const SizedBox(height: 14),
          const Text(
            'The network names this phone after the invite; the name here is for you.',
            style: TextStyle(color: Kit.muted, fontSize: 12),
            textAlign: TextAlign.center,
          ),
        ],
      ),
    );
  }
}

class _OrDivider extends StatelessWidget {
  const _OrDivider();
  @override
  Widget build(BuildContext context) => const Padding(
    padding: EdgeInsets.symmetric(vertical: 14),
    child: Row(
      children: [
        Expanded(child: Divider(color: Kit.border)),
        Padding(
          padding: EdgeInsets.symmetric(horizontal: 10),
          child: Text('or', style: TextStyle(color: Kit.muted)),
        ),
        Expanded(child: Divider(color: Kit.border)),
      ],
    ),
  );
}
