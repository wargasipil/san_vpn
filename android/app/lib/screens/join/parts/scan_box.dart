import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import '../../../theme.dart';

/// Builds the live camera view; tests swap it for a stub.
typedef ScannerBuilder = Widget Function(BuildContext context, ValueChanged<String> onCode);

/// The camera (mobile_scanner), reporting each QR's text.
Widget cameraScanner(BuildContext context, ValueChanged<String> onCode) => MobileScanner(
  controller: MobileScannerController(
    formats: const [BarcodeFormat.qrCode],
    detectionSpeed: DetectionSpeed.noDuplicates,
  ),
  onDetect: (capture) {
    for (final b in capture.barcodes) {
      final v = b.rawValue;
      if (v != null && v.isNotEmpty) onCode(v);
    }
  },
  errorBuilder: (context, error) => _ScanMessage('Camera unavailable: ${error.errorCode.name}. Paste the code below.'),
);

/// The dark square at the top of Join: tap to start the camera.
class ScanBox extends StatefulWidget {
  const ScanBox({super.key, required this.onCode, this.scanner = cameraScanner});
  final ValueChanged<String> onCode;
  final ScannerBuilder scanner;

  @override
  State<ScanBox> createState() => _ScanBoxState();
}

class _ScanBoxState extends State<ScanBox> {
  bool _on = false;

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        AspectRatio(
          aspectRatio: 1.15,
          child: ClipRRect(
            borderRadius: BorderRadius.circular(Kit.radius),
            child: ColoredBox(
              color: const Color(0xFF27272A),
              child: Stack(
                fit: StackFit.expand,
                children: [
                  if (_on) widget.scanner(context, widget.onCode),
                  if (!_on)
                    InkWell(
                      key: const Key('scan-start'),
                      onTap: () => setState(() => _on = true),
                      child: const Center(
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Icon(LucideIcons.scanQrCode, color: Colors.white70, size: 44),
                            SizedBox(height: 10),
                            Text('Tap to scan', style: TextStyle(color: Colors.white70, fontSize: 13)),
                          ],
                        ),
                      ),
                    ),
                  const IgnorePointer(child: Center(child: _Frame())),
                ],
              ),
            ),
          ),
        ),
        const SizedBox(height: 10),
        const Text(
          'Point the camera at the QR in your terminal',
          style: TextStyle(color: Kit.muted, fontSize: 13),
          textAlign: TextAlign.center,
        ),
        const Text(
          'san_vpn relay invite <name> --qr',
          style: TextStyle(color: Kit.muted, fontSize: 12, fontFamily: Kit.mono),
          textAlign: TextAlign.center,
        ),
      ],
    );
  }
}

class _Frame extends StatelessWidget {
  const _Frame();
  @override
  Widget build(BuildContext context) => FractionallySizedBox(
    widthFactor: 0.62,
    child: AspectRatio(
      aspectRatio: 1,
      child: DecoratedBox(
        decoration: BoxDecoration(
          border: Border.all(color: Colors.white, width: 2.5),
          borderRadius: BorderRadius.circular(14),
        ),
      ),
    ),
  );
}

class _ScanMessage extends StatelessWidget {
  const _ScanMessage(this.text);
  final String text;
  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Text(
        text,
        textAlign: TextAlign.center,
        style: const TextStyle(color: Colors.white70),
      ),
    ),
  );
}
