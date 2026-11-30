#!/usr/bin/env bash
# Live test for the instinct-lite project: real build + real APK analysis +
# real SQLite deletion test. Free tooling only, no push, no release.
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
WORK=/tmp/pentest
OUT=$WORK/report.txt
mkdir -p "$WORK"
: > "$OUT"
say() { echo "$*" | tee -a "$OUT"; }

export DEBIAN_FRONTEND=noninteractive
say "== [1/6] toolchain"
# No apt: a broken third-party repo blocks apt-get update in this image.
if ! command -v java >/dev/null 2>&1 || [ -z "${JAVA_HOME:-}" ]; then
  if [ ! -x "$WORK/jdk/bin/java" ]; then
    say "downloading portable JDK 17"
    curl -sSLo "$WORK/jdk.tar.gz" "https://api.adoptium.net/v3/binary/latest/17/ga/linux/x64/jdk/hotspot/normal/eclipse"
    mkdir -p "$WORK/jdk" && tar xzf "$WORK/jdk.tar.gz" -C "$WORK/jdk" --strip-components=1
  fi
  export JAVA_HOME="$WORK/jdk"
  export PATH="$JAVA_HOME/bin:$PATH"
fi
command -v java >/dev/null 2>&1 && say "java: $(java -version 2>&1 | head -1)" || say "java: MISSING"

SDK=$WORK/android-sdk
export ANDROID_SDK_ROOT=$SDK ANDROID_HOME=$SDK
if [ ! -d "$SDK/cmdline-tools/latest" ]; then
  say "== [2/6] android cmdline-tools"
  curl -sSLo "$WORK/cmdline.zip" https://dl.google.com/android/repository/commandlinetools-linux-11076708_latest.zip
  mkdir -p "$SDK/cmdline-tools"
  (unzip -q -o "$WORK/cmdline.zip" -d "$SDK/cmdline-tools" 2>/dev/null || python3 -m zipfile -e "$WORK/cmdline.zip" "$SDK/cmdline-tools")
  mv "$SDK/cmdline-tools/cmdline-tools" "$SDK/cmdline-tools/latest" 2>/dev/null || true
fi
yes | "$SDK/cmdline-tools/latest/bin/sdkmanager" --licenses >>"$OUT" 2>&1
"$SDK/cmdline-tools/latest/bin/sdkmanager" "platform-tools" "platforms;android-34" "build-tools;34.0.0" >>"$OUT" 2>&1
say "sdk: $(ls "$SDK/platforms" 2>/dev/null | tr '\n' ' ')"

say "== [3/6] gradle"
if ! command -v gradle >/dev/null 2>&1; then
  curl -sSLo "$WORK/gradle.zip" https://services.gradle.org/distributions/gradle-8.7-bin.zip
  (unzip -q -o "$WORK/gradle.zip" -d "$WORK" 2>/dev/null || python3 -m zipfile -e "$WORK/gradle.zip" "$WORK")
  export PATH="$WORK/gradle-8.7/bin:$PATH"
fi
say "gradle: $(gradle --version 2>/dev/null | awk '/^Gradle/{print $2}')"

say "== [4/6] build instinct-lite"
rm -rf "$WORK/instinct-lite"
git clone -q https://github.com/Mohamed2820/instinct-lite.git "$WORK/instinct-lite"
cd "$WORK/instinct-lite"
echo "sdk.dir=$SDK" > local.properties
gradle -q --no-daemon testDebugUnitTest >>"$OUT" 2>&1 && say "unit tests: PASS" || say "unit tests: FAIL"
gradle -q --no-daemon assembleDebug >>"$OUT" 2>&1 && say "assembleDebug: PASS" || say "assembleDebug: FAIL"
APK=app/build/outputs/apk/debug/app-debug.apk
if [ -f "$APK" ]; then
  say "apk: $(stat -c%s "$APK") bytes, sha256 $(sha256sum "$APK" | cut -c1-16)"
  say "== [5/6] real APK analysis"
  BT=$SDK/build-tools/34.0.0
  say "-- signature:"; "$BT/apksigner" verify --print-certs "$APK" 2>&1 | head -6 | tee -a "$OUT"
  say "-- manifest flags:"; "$BT/aapt2" dump xmltree --file AndroidManifest.xml "$APK" 2>/dev/null | grep -iE 'allowBackup|exported|uses-permission|android.permission.INTERNET|debuggable' | sed 's/^ *//' | head -20 | tee -a "$OUT"
else
  say "apk: NOT BUILT"
fi

say "== [6/6] sqlite deletion test (same schema as Db.kt)"
cp -f "$SCRIPT_DIR/sqlite_delete_test.py" "$WORK/" 2>/dev/null || true
python3 "$WORK/sqlite_delete_test.py" 2>&1 | tee -a "$OUT"
say "== done"
