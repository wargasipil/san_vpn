import 'package:material_ui/material_ui.dart';

import 'core/controller.dart';
import 'screens/join/join_screen.dart';
import 'screens/join/parts/scan_box.dart';
import 'screens/shell.dart';
import 'theme.dart';

/// Join until this phone is a member, then the Connect/Members/Settings shell.
class SanVpnApp extends StatefulWidget {
  const SanVpnApp({super.key, required this.c, this.scanner = cameraScanner, this.initialTab = 0, this.now});
  final VpnController c;
  final ScannerBuilder scanner;
  final int initialTab;
  final DateTime Function()? now;

  @override
  State<SanVpnApp> createState() => _SanVpnAppState();
}

class _SanVpnAppState extends State<SanVpnApp> {
  final _messenger = GlobalKey<ScaffoldMessengerState>();

  @override
  void initState() {
    super.initState();
    widget.c.addListener(_showMessage);
  }

  @override
  void dispose() {
    widget.c.removeListener(_showMessage);
    super.dispose();
  }

  // Errors from the core (a refused join is shown on Join itself).
  void _showMessage() {
    if (widget.c.message == null || !widget.c.joined) return;
    final m = widget.c.takeMessage()!;
    _messenger.currentState?.showSnackBar(SnackBar(content: Text(m)));
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'San VPN',
      debugShowCheckedModeBanner: false,
      scaffoldMessengerKey: _messenger,
      theme: kitTheme(),
      home: ListenableBuilder(
        listenable: widget.c,
        builder: (context, _) {
          final c = widget.c;
          if (c.loading) return const Scaffold(body: Center(child: CircularProgressIndicator()));
          if (!c.joined) return JoinScreen(c: c, scanner: widget.scanner);
          return Shell(c: c, initialTab: widget.initialTab, now: widget.now);
        },
      ),
    );
  }
}
