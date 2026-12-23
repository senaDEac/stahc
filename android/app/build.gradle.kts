plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "dev.stahc.app"
    compileSdk = 36
    // SDK em /home/android-sdk é root-owned: usar o build-tools já
    // instalado (36.0.0) para o AGP não tentar baixar o 35.
    buildToolsVersion = "36.0.0"

    defaultConfig {
        applicationId = "dev.stahc.app"
        minSdk = 26
        targetSdk = 36
        versionCode = 1
        versionName = "0.1.0"
    }

    buildTypes {
        release {
            isMinifyEnabled = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
}

dependencies {
    // stahc.aar é gerado por scripts/bin/android-apk-build.sh
    // (gomobile bind stahc/mobile) e copiado para app/libs/.
    implementation(fileTree(mapOf("dir" to "libs", "include" to listOf("*.aar", "*.jar"))))
}
