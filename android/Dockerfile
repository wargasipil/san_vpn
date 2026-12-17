# The Android toolchain for san_vpn, in one image, so the PC that builds the
# app stays clean: Flutter, the Android SDK (one platform, one build-tools,
# platform-tools for adb, one NDK), JDK 17, Go and gomobile. No emulator
# images: the app is tried on a real phone over wireless debugging.
#
# Normally driven through compose, from the repository root:
#
#   docker compose -f android/compose.yaml build
#   docker compose -f android/compose.yaml run --rm builder core
#
# See android/README.md. Every version is pinned here; bump them together
# (Flutter's own defaults decide compileSdk and the NDK of a Flutter app:
# FlutterExtension.kt in the Flutter release).
FROM debian:bookworm-slim

ARG GO_VERSION=1.26.12
ARG GO_SHA256=625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f
ARG GOMOBILE_VERSION=v0.0.0-20261210021432-8278c22f72ca
ARG FLUTTER_VERSION=3.50.3
ARG FLUTTER_SHA256=2e33e549e2dc61593bad95296ca55da2bae072c2d84e9c010d80a982037364ce
ARG CMDLINE_TOOLS=17093898
ARG CMDLINE_TOOLS_SHA1=004febf4fc1c08a429c3a8bb9811ce5b48c69652
ARG ANDROID_PLATFORM=android-36
ARG BUILD_TOOLS=36.0.0
ARG NDK_VERSION=28.2.13676358

ENV DEBIAN_FRONTEND=noninteractive \
    LANG=C.UTF-8 \
    JAVA_HOME=/usr/lib/jvm/java-17-openjdk-amd64 \
    ANDROID_HOME=/opt/android-sdk \
    ANDROID_SDK_ROOT=/opt/android-sdk \
    ANDROID_NDK_HOME=/opt/android-sdk/ndk/${NDK_VERSION} \
    FLUTTER_ROOT=/opt/flutter \
    GOROOT=/usr/local/go \
    GOPATH=/go \
    GOTOOLCHAIN=local \
    GOFLAGS=-buildvcs=false \
    PUB_CACHE=/root/.pub-cache \
    GRADLE_USER_HOME=/root/.gradle \
    FLUTTER_SUPPRESS_ANALYTICS=true \
    CI=true
ENV PATH=/usr/local/go/bin:/go/bin:/opt/flutter/bin:/opt/android-sdk/cmdline-tools/latest/bin:/opt/android-sdk/platform-tools:${PATH}

# Base tools and JDK 17 (headless: nothing here draws a window).
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ca-certificates curl git unzip xz-utils zip file openjdk-17-jdk-headless \
 && rm -rf /var/lib/apt/lists/*

# Go, the version go.mod asks for, and gomobile + gobind next to it (GOBIN
# outside /go, which compose mounts as the module cache volume).
RUN curl -fsSLo /tmp/go.tgz https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz \
 && echo "${GO_SHA256}  /tmp/go.tgz" | sha256sum -c - \
 && tar -C /usr/local -xzf /tmp/go.tgz \
 && rm /tmp/go.tgz \
 && GOBIN=/usr/local/go/bin GOMODCACHE=/tmp/gomod GOCACHE=/tmp/gocache \
      go install golang.org/x/mobile/cmd/gomobile@${GOMOBILE_VERSION} golang.org/x/mobile/cmd/gobind@${GOMOBILE_VERSION} \
 && rm -rf /tmp/gomod /tmp/gocache

# Android SDK: command-line tools, then only what a build needs.
RUN mkdir -p ${ANDROID_HOME}/cmdline-tools \
 && curl -fsSLo /tmp/clt.zip https://dl.google.com/android/repository/commandlinetools-linux-${CMDLINE_TOOLS}_latest.zip \
 && echo "${CMDLINE_TOOLS_SHA1}  /tmp/clt.zip" | sha1sum -c - \
 && unzip -q /tmp/clt.zip -d ${ANDROID_HOME}/cmdline-tools \
 && mv ${ANDROID_HOME}/cmdline-tools/cmdline-tools ${ANDROID_HOME}/cmdline-tools/latest \
 && rm /tmp/clt.zip \
 && yes | sdkmanager --licenses > /dev/null \
 && sdkmanager --install \
      "platform-tools" \
      "platforms;${ANDROID_PLATFORM}" \
      "build-tools;${BUILD_TOOLS}" \
      "ndk;${NDK_VERSION}" > /dev/null \
 && rm -rf /root/.android/cache /tmp/*

# Flutter stable, with only the Android engine artifacts.
RUN curl -fsSLo /tmp/flutter.tar.xz https://storage.googleapis.com/flutter_infra_release/releases/stable/linux/flutter_linux_${FLUTTER_VERSION}-stable.tar.xz \
 && echo "${FLUTTER_SHA256}  /tmp/flutter.tar.xz" | sha256sum -c - \
 && tar -C /opt -xJf /tmp/flutter.tar.xz \
 && rm /tmp/flutter.tar.xz \
 && git config --global --add safe.directory '*' \
 && flutter config --no-analytics --no-cli-animations \
      --no-enable-web --no-enable-linux-desktop --no-enable-macos-desktop --no-enable-windows-desktop \
      --no-enable-ios --android-sdk ${ANDROID_HOME} > /dev/null \
 && dart --disable-analytics > /dev/null \
 && flutter precache --android --no-ios --no-web --no-linux --no-macos --no-windows --no-fuchsia --no-universal \
 && (yes | flutter doctor --android-licenses > /dev/null 2>&1 || true) \
 && rm -rf /root/.pub-cache /tmp/*

WORKDIR /src
ENTRYPOINT ["bash", "/src/android/builder.sh"]
CMD ["help"]
