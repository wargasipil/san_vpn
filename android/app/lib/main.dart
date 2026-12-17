import 'package:material_ui/material_ui.dart';

import 'app.dart';
import 'core/controller.dart';
import 'core/vpn_api.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  final c = VpnController(ChannelVpnApi())..start();
  runApp(SanVpnApp(c: c));
}
