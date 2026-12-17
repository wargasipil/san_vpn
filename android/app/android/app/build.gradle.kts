plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

// The release signing key never lives in the repository or the image: the
// release workflow (or San, by hand) points these variables at a keystore
// file and its passwords. Without them a release build is left unsigned;
// debug builds use the builder's throwaway debug key, as always.
val releaseKeystore: String? = System.getenv("SANVPN_KEYSTORE")?.takeIf { it.isNotBlank() }

android {
    namespace = "id.getresolved.sanvpn"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "id.getresolved.sanvpn"
        minSdk = flutter.minSdkVersion
        targetSdk = flutter.targetSdkVersion
        // From the san_vpn version: builder.sh and the release workflow pass
        // --build-name and --build-number (android/version.sh).
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    signingConfigs {
        if (releaseKeystore != null) {
            create("release") {
                storeFile = file(releaseKeystore)
                storePassword = System.getenv("SANVPN_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("SANVPN_KEY_ALIAS")
                keyPassword = System.getenv("SANVPN_KEY_PASSWORD")?.takeIf { it.isNotBlank() }
                    ?: System.getenv("SANVPN_KEYSTORE_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            signingConfig = if (releaseKeystore != null) signingConfigs.getByName("release") else null
            // The Go core is called from native code by name: keep it.
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }
}

dependencies {
    // The Go core (mobile/ in the repository), built by `builder.sh core`.
    implementation(files("../../libs/sanvpn.aar"))
    testImplementation("junit:junit:4.13.2")
    // Android's org.json is a stub on the JVM; the real one for unit tests.
    testImplementation("org.json:json:20250517")
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

flutter {
    source = "../.."
}
