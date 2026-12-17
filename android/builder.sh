#!/usr/bin/env bash
# The commands of the san_vpn Android builder. Runs inside the container
# (android/Dockerfile), with the repository mounted at /src:
#
#   docker compose -f android/compose.yaml run --rm builder <command>
#
# Commands:
#   core      gomobile bind ./mobile -> android/app/libs/sanvpn.aar
#   build     the Flutter app's debug APK -> android/build/san_vpn-debug.apk
#   test      flutter analyze, the Flutter tests (screens, goldens) and the
#             Kotlin unit tests
#   screens   re-render the four screens' screenshots (test/goldens/*.png)
#   release   the release APK, signed when SANVPN_KEYSTORE & co are set
#             -> android/build/san_vpn-android.apk
#   pair      adb pair with the phone once (ADB_PAIR=ip:port ADB_CODE=123456)
#   install   adb install the debug APK on the phone (ADB_TARGET=ip:port)
#   toolcheck build a throwaway `flutter create` app, to prove the toolchain
#   doctor    flutter doctor -v and the tool versions
#   shell     a bash shell in the container
set -euo pipefail

cd /src
AAR=android/app/libs/sanvpn.aar
APP=android/app
APK_OUT=android/build/san_vpn-debug.apk
RELEASE_OUT=android/build/san_vpn-android.apk
# Phones: 64-bit ARM, and 32-bit ARM for older ones. Add android/amd64 for an
# x86 tablet; each target adds about a minute and some MB to the AAR.
TARGETS=${GOMOBILE_TARGETS:-android/arm64,android/arm}
# Android 7.0, Flutter's minSdk: the app and the core must agree.
ANDROID_API=24
# The app's versionName/versionCode follow the san_vpn version: VERSION=v0.8.0
# for a release, empty for a dev build of the last tag (android/version.sh).
read -r BUILD_NAME BUILD_NUMBER < <(bash /src/android/version.sh "${VERSION:-}")
VERSION=${VERSION:-v$BUILD_NAME}

say() { printf '\n== %s\n' "$*"; }

core() {
	say "gomobile bind ./mobile ($TARGETS, API $ANDROID_API, version $VERSION)"
	mkdir -p "$(dirname "$AAR")"
	local start=$SECONDS
	gomobile bind \
		-target="$TARGETS" \
		-androidapi "$ANDROID_API" \
		-javapkg com.wargasipil.sanvpn \
		-trimpath \
		-ldflags "-s -w -X github.com/wargasipil/san_vpn/mobile.version=$VERSION" \
		-o "$AAR" \
		./mobile
	ls -l "$AAR"
	echo "classes:"
	unzip -p "$AAR" classes.jar > /tmp/classes.jar
	unzip -l /tmp/classes.jar | awk '/\.class$/ {print "  " $4}'
	echo "native libraries:"
	unzip -l "$AAR" | awk '/\.so$/ {printf "  %s (%d bytes)\n", $4, $1}'
	echo "done in $((SECONDS - start)) s"
}

build() {
	if [ ! -f "$APP/pubspec.yaml" ]; then
		echo "No Flutter app yet: $APP/pubspec.yaml is missing (the app is card A2)." >&2
		echo "To check the toolchain itself, run: ... run --rm builder toolcheck" >&2
		exit 2
	fi
	[ -f "$AAR" ] || core
	say "flutter build apk --debug ($APP, $BUILD_NAME / $BUILD_NUMBER)"
	local start=$SECONDS
	cd "$APP"
	flutter pub get
	flutter build apk --debug --build-name "$BUILD_NAME" --build-number "$BUILD_NUMBER"
	cd /src
	mkdir -p "$(dirname "$APK_OUT")"
	cp "$APP/build/app/outputs/flutter-apk/app-debug.apk" "$APK_OUT"
	ls -l "$APK_OUT"
	echo "done in $((SECONDS - start)) s"
}

# The release APK, as the release workflow builds it. Signed when the
# keystore variables are set (see android/README.md, "Release signing");
# without them it is left unsigned, which no phone installs.
release() {
	[ -f "$AAR" ] || core
	say "flutter build apk --release ($BUILD_NAME / $BUILD_NUMBER)"
	if [ -z "${SANVPN_KEYSTORE:-}" ]; then
		echo "SANVPN_KEYSTORE is not set: the APK will be unsigned." >&2
	fi
	cd "$APP"
	flutter pub get
	flutter build apk --release --build-name "$BUILD_NAME" --build-number "$BUILD_NUMBER"
	cd /src
	mkdir -p "$(dirname "$RELEASE_OUT")"
	cp "$APP/build/app/outputs/flutter-apk/app-release.apk" "$RELEASE_OUT"
	ls -l "$RELEASE_OUT"
}

# Not "test": that would hide the shell builtin.
tests() {
	[ -f "$AAR" ] || core
	local start=$SECONDS
	cd "$APP"
	flutter pub get
	say "flutter analyze"
	flutter analyze
	say "flutter test"
	flutter test
	say "Kotlin unit tests (gradle testDebugUnitTest)"
	# flutter build writes android/local.properties, which Gradle needs.
	[ -f android/local.properties ] || flutter build apk --config-only
	(cd android && ./gradlew --no-daemon -q :app:testDebugUnitTest)
	cat build/app/test-results/testDebugUnitTest/*.xml | grep -o '<testsuite [^>]*' |
		awk -F'"' '{for (i = 1; i < NF; i++) {if ($i ~ /tests=$/) t += $(i+1); if ($i ~ /failures=$/) f += $(i+1)}} END {print "Kotlin unit tests: " t ", failures: " f}'
	echo "done in $((SECONDS - start)) s"
}

screens() {
	cd "$APP"
	flutter pub get
	flutter test --update-goldens test/screenshots_test.dart
	ls -l test/goldens
}

pair() {
	: "${ADB_PAIR:?set ADB_PAIR=<phone ip>:<pairing port> from Wireless debugging > Pair device with pairing code}"
	: "${ADB_CODE:?set ADB_CODE=<the six-digit pairing code>}"
	adb start-server > /dev/null
	adb pair "$ADB_PAIR" "$ADB_CODE"
}

install() {
	: "${ADB_TARGET:?set ADB_TARGET=<phone ip>:<port> from Wireless debugging (or 5555 after adb tcpip)}"
	[ -f "$APK_OUT" ] || { echo "No APK yet: run build first." >&2; exit 2; }
	adb start-server > /dev/null
	adb connect "$ADB_TARGET"
	adb -s "$ADB_TARGET" wait-for-device
	adb -s "$ADB_TARGET" install -r "$APK_OUT"
}

toolcheck() {
	say "flutter create + build apk --debug, in /tmp (nothing written to the repo)"
	local start=$SECONDS
	cd /tmp
	rm -rf toolcheck
	flutter create --platforms=android --org com.wargasipil.toolcheck --project-name toolcheck toolcheck > /dev/null
	cd toolcheck
	flutter build apk --debug
	ls -l build/app/outputs/flutter-apk/app-debug.apk
	echo "done in $((SECONDS - start)) s"
}

doctor() {
	flutter --version
	go version
	gomobile version 2>/dev/null || true
	java -version 2>&1 | head -1
	sdkmanager --list_installed 2>/dev/null | sed -n '/Installed packages/,$p'
	adb version | head -1
	flutter doctor -v || true
}

case "${1:-help}" in
	core) core ;;
	build) build ;;
	release) release ;;
	test) tests ;;
	screens) screens ;;
	pair) pair ;;
	install) install ;;
	toolcheck) toolcheck ;;
	doctor) doctor ;;
	shell) shift; exec bash "$@" ;;
	help | -h | --help) sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//' ;;
	*) echo "unknown command: $1 (try help)" >&2; exit 2 ;;
esac
