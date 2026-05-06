package com.codeup.tailweb;

public final class TailBackend {
    static {
        System.loadLibrary("tailweb");
    }

    private TailBackend() {
    }

    public static int start(String stateDir, String hostname, String authKey, String controlUrl) {
        return startNative(nullToEmpty(stateDir), nullToEmpty(hostname), nullToEmpty(authKey), nullToEmpty(controlUrl));
    }

    public static void stop() {
        stopNative();
    }

    public static String statusJson() {
        String raw = statusJsonNative();
        return raw == null ? "{}" : raw;
    }

    private static String nullToEmpty(String value) {
        return value == null ? "" : value;
    }

    private static native int startNative(String stateDir, String hostname, String authKey, String controlUrl);

    private static native void stopNative();

    private static native String statusJsonNative();
}
