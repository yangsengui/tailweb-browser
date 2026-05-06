package com.codeup.tailweb;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.view.inputmethod.EditorInfo;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import androidx.webkit.ProxyConfig;
import androidx.webkit.ProxyController;

import java.io.File;
import java.util.Locale;

public class MainActivity extends Activity {
    private static final String PREFS = "tailweb";
    private static final String PREF_AUTH_KEY = "auth_key";
    private static final String PREF_CONTROL_URL = "control_url";
    private static final String DEFAULT_HOSTNAME = "tailweb-android";

    private final Handler handler = new Handler(Looper.getMainLooper());

    private WebView webView;
    private EditText urlInput;
    private EditText authKeyInput;
    private EditText controlUrlInput;
    private TextView statusText;
    private TextView detailText;
    private Button loginButton;
    private ProgressBar progressBar;
    private SharedPreferences prefs;
    private String authUrl = "";
    private int proxyPort = 0;
    private boolean proxyApplied = false;
    private boolean homeLoaded = false;

    private final Runnable statusPoller = new Runnable() {
        @Override
        public void run() {
            refreshStatus();
            handler.postDelayed(this, 2000);
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        prefs = getSharedPreferences(PREFS, MODE_PRIVATE);
        buildUi();
        startBackend();
        handler.post(statusPoller);
    }

    @Override
    protected void onDestroy() {
        handler.removeCallbacks(statusPoller);
        super.onDestroy();
    }

    @Override
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
            return;
        }
        super.onBackPressed();
    }

    @SuppressLint("SetJavaScriptEnabled")
    private void buildUi() {
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(Color.WHITE);

        LinearLayout toolbar = new LinearLayout(this);
        toolbar.setOrientation(LinearLayout.HORIZONTAL);
        toolbar.setGravity(Gravity.CENTER_VERTICAL);
        toolbar.setPadding(dp(10), dp(8), dp(10), dp(6));
        toolbar.setBackgroundColor(Color.rgb(248, 250, 252));
        root.addView(toolbar, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        urlInput = new EditText(this);
        urlInput.setSingleLine(true);
        urlInput.setHint("100.x.x.x:port 或 nas.tailnet.ts.net");
        urlInput.setText("http://100.100.100.100");
        urlInput.setImeOptions(EditorInfo.IME_ACTION_GO);
        urlInput.setInputType(android.text.InputType.TYPE_TEXT_VARIATION_URI);
        toolbar.addView(urlInput, new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1));

        Button goButton = new Button(this);
        goButton.setText("打开");
        toolbar.addView(goButton, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        progressBar = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
        progressBar.setMax(100);
        progressBar.setVisibility(View.GONE);
        root.addView(progressBar, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, dp(3)));

        LinearLayout statusPanel = new LinearLayout(this);
        statusPanel.setOrientation(LinearLayout.VERTICAL);
        statusPanel.setPadding(dp(12), dp(8), dp(12), dp(8));
        statusPanel.setBackgroundColor(Color.rgb(241, 245, 249));
        root.addView(statusPanel, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        statusText = new TextView(this);
        statusText.setTextColor(Color.rgb(15, 23, 42));
        statusText.setTextSize(14);
        statusPanel.addView(statusText);

        detailText = new TextView(this);
        detailText.setTextColor(Color.rgb(71, 85, 105));
        detailText.setTextSize(12);
        statusPanel.addView(detailText);

        LinearLayout actions = new LinearLayout(this);
        actions.setOrientation(LinearLayout.HORIZONTAL);
        actions.setGravity(Gravity.CENTER_VERTICAL);
        actions.setPadding(0, dp(6), 0, 0);
        statusPanel.addView(actions, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        loginButton = new Button(this);
        loginButton.setText("登录 Tailscale");
        loginButton.setEnabled(false);
        actions.addView(loginButton, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        Button restartButton = new Button(this);
        restartButton.setText("重连");
        actions.addView(restartButton, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        ScrollView settingsScroller = new ScrollView(this);
        LinearLayout settings = new LinearLayout(this);
        settings.setOrientation(LinearLayout.VERTICAL);
        settings.setPadding(dp(12), dp(8), dp(12), dp(8));
        settingsScroller.addView(settings);
        root.addView(settingsScroller, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        authKeyInput = new EditText(this);
        authKeyInput.setSingleLine(true);
        authKeyInput.setHint("可选：预授权 Auth Key，保存后可自动上线");
        authKeyInput.setText(prefs.getString(PREF_AUTH_KEY, ""));
        settings.addView(authKeyInput, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        controlUrlInput = new EditText(this);
        controlUrlInput.setSingleLine(true);
        controlUrlInput.setHint("可选：Control URL，例如 Headscale 地址");
        controlUrlInput.setText(prefs.getString(PREF_CONTROL_URL, ""));
        settings.addView(controlUrlInput, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        Button saveButton = new Button(this);
        saveButton.setText("保存并重连");
        settings.addView(saveButton, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT));

        webView = new WebView(this);
        WebSettings settingsWeb = webView.getSettings();
        settingsWeb.setJavaScriptEnabled(true);
        settingsWeb.setDomStorageEnabled(true);
        settingsWeb.setDatabaseEnabled(true);
        settingsWeb.setLoadWithOverviewMode(true);
        settingsWeb.setUseWideViewPort(true);
        settingsWeb.setMixedContentMode(WebSettings.MIXED_CONTENT_ALWAYS_ALLOW);

        webView.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                urlInput.setText(request.getUrl().toString());
                return false;
            }
        });
        webView.setWebChromeClient(new WebChromeClient() {
            @Override
            public void onProgressChanged(WebView view, int newProgress) {
                progressBar.setProgress(newProgress);
                progressBar.setVisibility(newProgress >= 100 ? View.GONE : View.VISIBLE);
            }
        });
        root.addView(webView, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1));

        goButton.setOnClickListener(v -> loadTypedUrl());
        urlInput.setOnEditorActionListener((v, actionId, event) -> {
            if (actionId == EditorInfo.IME_ACTION_GO) {
                loadTypedUrl();
                return true;
            }
            return false;
        });
        loginButton.setOnClickListener(v -> openAuthUrl());
        restartButton.setOnClickListener(v -> restartBackend());
        saveButton.setOnClickListener(v -> {
            prefs.edit()
                    .putString(PREF_AUTH_KEY, authKeyInput.getText().toString().trim())
                    .putString(PREF_CONTROL_URL, controlUrlInput.getText().toString().trim())
                    .apply();
            restartBackend();
        });

        setContentView(root);
    }

    private void startBackend() {
        File stateDir = new File(getFilesDir(), "tailscale-state");
        int code = TailBackend.start(
                stateDir.getAbsolutePath(),
                DEFAULT_HOSTNAME,
                prefs.getString(PREF_AUTH_KEY, ""),
                prefs.getString(PREF_CONTROL_URL, "")
        );
        if (code != 0) {
            Toast.makeText(this, "Tailscale 后端启动失败: " + code, Toast.LENGTH_LONG).show();
        }
        refreshStatus();
    }

    private void restartBackend() {
        TailBackend.stop();
        proxyApplied = false;
        proxyPort = 0;
        homeLoaded = false;
        startBackend();
    }

    private void refreshStatus() {
        try {
            JSONObject status = new JSONObject(TailBackend.statusJson());
            int port = status.optInt("proxyPort", 0);
            if (port > 0 && port != proxyPort) {
                applyWebViewProxy(port);
            }

            authUrl = status.optString("authUrl", "");
            loginButton.setEnabled(!authUrl.isEmpty());

            String state = status.optString("backendState", "Unknown");
            JSONArray ips = status.optJSONArray("tailscaleIps");
            String ipText = ips == null || ips.length() == 0 ? "未分配" : joinArray(ips);
            statusText.setText(String.format(Locale.US, "Tailscale: %s | IP: %s | WebView 代理: %s", state, ipText, port > 0 ? "127.0.0.1:" + port : "未启动"));

            StringBuilder details = new StringBuilder();
            String magicDns = status.optString("magicDnsSuffix", "");
            if (!magicDns.isEmpty()) {
                details.append("MagicDNS: ").append(magicDns).append('\n');
            }
            String lastError = status.optString("lastError", "");
            if (!lastError.isEmpty()) {
                details.append("错误: ").append(lastError).append('\n');
            }
            String lastLog = status.optString("lastLog", "");
            if (!lastLog.isEmpty()) {
                details.append("日志: ").append(lastLog);
            }
            detailText.setText(details.toString());
        } catch (JSONException e) {
            statusText.setText("状态解析失败: " + e.getMessage());
        }
    }

    private void applyWebViewProxy(int port) {
        proxyPort = port;
        ProxyConfig config = new ProxyConfig.Builder()
                .addProxyRule("http://127.0.0.1:" + port)
                .addBypassRule("localhost")
                .addBypassRule("127.0.0.1")
                .build();
        ProxyController.getInstance().setProxyOverride(config, getMainExecutor(), () -> {
            proxyApplied = true;
            if (!homeLoaded) {
                loadHome();
            }
        });
    }

    private void loadHome() {
        homeLoaded = true;
        String html = "<html><body style='font-family:sans-serif;padding:24px;color:#0f172a'>"
                + "<h2>TailWeb 已启动</h2>"
                + "<p>这个 WebView 的 HTTP/HTTPS 流量会走 App 内代理；100.64.0.0/10、*.ts.net 和 MagicDNS 短名称会通过内置 Tailscale userspace 网络访问。</p>"
                + "<p>首次使用请点击上方的 <b>登录 Tailscale</b>，或填入预授权 Auth Key 后保存并重连。</p>"
                + "<p>示例：<code>http://100.x.x.x:8080</code>、<code>https://nas.your-tailnet.ts.net</code>、<code>http://nas</code></p>"
                + "</body></html>";
        webView.loadDataWithBaseURL("https://tailweb.local/", html, "text/html", "UTF-8", null);
    }

    private void loadTypedUrl() {
        if (!proxyApplied) {
            Toast.makeText(this, "WebView 代理还未就绪", Toast.LENGTH_SHORT).show();
            return;
        }
        String raw = urlInput.getText().toString().trim();
        if (raw.isEmpty()) {
            return;
        }
        if (!raw.matches("^[a-zA-Z][a-zA-Z0-9+.-]*://.*")) {
            raw = "http://" + raw;
        }
        webView.loadUrl(raw);
    }

    private void openAuthUrl() {
        if (authUrl.isEmpty()) {
            Toast.makeText(this, "还没有登录链接", Toast.LENGTH_SHORT).show();
            return;
        }
        startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(authUrl)));
    }

    private String joinArray(JSONArray array) throws JSONException {
        StringBuilder builder = new StringBuilder();
        for (int i = 0; i < array.length(); i++) {
            if (i > 0) {
                builder.append(", ");
            }
            builder.append(array.getString(i));
        }
        return builder.toString();
    }

    private int dp(int value) {
        return (int) (value * getResources().getDisplayMetrics().density + 0.5f);
    }
}
