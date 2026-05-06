#!/usr/bin/env sh
set -eu

export ANDROID_HOME="${ANDROID_HOME:-/root/android-sdk}"
export ANDROID_SDK_ROOT="${ANDROID_SDK_ROOT:-$ANDROID_HOME}"

/root/gradle-8.7/bin/gradle --no-daemon assembleDebug
