// San UI Kit's look for the app: indigo brand, light neutral surfaces,
// flat Lucide icons in the brand colour.
import 'package:material_ui/material_ui.dart';

abstract final class Kit {
  static const brand = Color(0xFF4F46E5);
  static const brandSubtle = Color(0xFFEEF2FF);
  static const bg = Color(0xFFF4F4F5);
  static const surface = Colors.white;
  static const border = Color(0xFFE4E4E7);
  static const text = Color(0xFF18181B);
  static const muted = Color(0xFF71717A);
  static const code = Color(0xFF18181B);
  static const online = Color(0xFF16A34A);
  static const offline = Color(0xFFA1A1AA);
  static const danger = Color(0xFFDC2626);
  static const warning = Color(0xFFB45309);
  static const warningBg = Color(0xFFFFFBEB);
  static const radius = 12.0;
  static const mono = 'monospace';
}

ThemeData kitTheme() {
  final scheme = ColorScheme.fromSeed(seedColor: Kit.brand, primary: Kit.brand, surface: Kit.surface);
  return ThemeData(
    colorScheme: scheme,
    scaffoldBackgroundColor: Kit.bg,
    dividerColor: Kit.border,
    appBarTheme: const AppBarTheme(
      backgroundColor: Kit.surface,
      foregroundColor: Kit.text,
      elevation: 0,
      scrolledUnderElevation: 0,
    ),
    snackBarTheme: const SnackBarThemeData(behavior: SnackBarBehavior.floating),
    switchTheme: SwitchThemeData(
      thumbColor: WidgetStateProperty.resolveWith((s) => Colors.white),
      trackColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? Kit.brand : Kit.border),
      trackOutlineColor: WidgetStateProperty.all(Colors.transparent),
    ),
    navigationBarTheme: NavigationBarThemeData(
      backgroundColor: Kit.surface,
      indicatorColor: Kit.brandSubtle,
      labelTextStyle: WidgetStateProperty.resolveWith(
        (s) => TextStyle(
          fontSize: 12,
          fontWeight: s.contains(WidgetState.selected) ? FontWeight.w600 : FontWeight.w400,
          color: s.contains(WidgetState.selected) ? Kit.brand : Kit.muted,
        ),
      ),
      iconTheme: WidgetStateProperty.resolveWith(
        (s) => IconThemeData(size: 22, color: s.contains(WidgetState.selected) ? Kit.brand : Kit.muted),
      ),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: Kit.surface,
      isDense: true,
      contentPadding: const EdgeInsets.symmetric(horizontal: 12, vertical: 14),
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(10),
        borderSide: const BorderSide(color: Kit.border),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(10),
        borderSide: const BorderSide(color: Kit.border),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(10),
        borderSide: const BorderSide(color: Kit.brand, width: 1.5),
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: Kit.brand,
        minimumSize: const Size.fromHeight(46),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
      ),
    ),
  );
}
