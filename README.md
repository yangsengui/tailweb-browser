# TailWeb Browser

TailWeb Browser is an Android WebView browser with an embedded Tailscale userspace backend.

It does not start Android `VpnService` and does not change the phone-wide proxy. Only this app's WebView is pointed at the app-local HTTP proxy.

## What It Does

- Starts a Tailscale `tsnet` backend inside the app process.
- Starts a local HTTP/HTTPS proxy on `127.0.0.1:<port>`.
- Applies that proxy only to this app's WebView through AndroidX WebKit `ProxyController`.
- Routes `100.64.0.0/10`, Tailscale IPv6, `*.ts.net`, and MagicDNS short names through Tailscale.
- Routes normal public hosts through the phone's normal network so regular browsing still works.

## First Run

1. Install the APK on an Android arm64 device running Android 10 or newer.
2. Open TailWeb.
3. Either click `登录 Tailscale` and finish the auth flow, or paste a reusable/pre-authorized auth key and tap `保存并重连`.
4. After the state changes to `Running`, open URLs like `http://100.x.x.x:8080`, `https://host.tailnet.ts.net`, or `http://hostname`.

The Tailscale state is stored in the app's private files directory, so subsequent launches reconnect automatically after first authorization.

## Build

From this directory:

```sh
sh scripts/build-debug-apk.sh
```

Output:

```text
app/build/outputs/apk/debug/app-debug.apk
```

## Current Target

- ABI: `arm64-v8a`
- minSdk: `29`
- Tailscale module: `tailscale.com v1.84.3`
- Native backend: Go `c-shared` library loaded through JNI

## Notes

- This is a debug-signed APK. For public distribution, create a release signing config.
- Keeping an auth key in app preferences is convenient but less secure than interactive login. Prefer a reusable key only for private testing.
- The browser uses smart routing. Public internet traffic is proxied inside the app but dialed normally, while tailnet addresses use Tailscale.
