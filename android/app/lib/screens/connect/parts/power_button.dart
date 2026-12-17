import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';

import '../../../core/models.dart';
import '../../../theme.dart';

/// The big round toggle: filled indigo while on, outlined while off, with a
/// spinning ring while it is connecting.
class PowerButton extends StatelessWidget {
  const PowerButton({super.key, required this.state, required this.onPressed});
  final VpnState state;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final on = state != VpnState.stopped;
    final working = state == VpnState.connecting || state == VpnState.disconnected;
    return Semantics(
      button: true,
      toggled: on,
      label: on ? 'Disconnect' : 'Connect',
      child: SizedBox.square(
        dimension: 168,
        child: Stack(
          alignment: Alignment.center,
          children: [
            if (working)
              const SizedBox.square(
                dimension: 168,
                child: CircularProgressIndicator(strokeWidth: 3, color: Kit.brand, backgroundColor: Kit.brandSubtle),
              ),
            Material(
              color: on ? Kit.brand : Kit.surface,
              shape: CircleBorder(side: BorderSide(color: on ? Kit.brand : Kit.border, width: 2)),
              elevation: on ? 6 : 0,
              shadowColor: Kit.brand.withValues(alpha: 0.5),
              child: InkWell(
                key: const Key('power'),
                customBorder: const CircleBorder(),
                onTap: onPressed,
                child: SizedBox.square(
                  dimension: 150,
                  child: Icon(LucideIcons.power, size: 58, color: on ? Colors.white : Kit.brand),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

String stateTitle(VpnState s) => switch (s) {
  VpnState.connected => 'Connected',
  VpnState.connecting => 'Connecting…',
  VpnState.disconnected => 'Reconnecting…',
  VpnState.asleep => 'On demand: asleep',
  VpnState.stopped => 'Off',
};
