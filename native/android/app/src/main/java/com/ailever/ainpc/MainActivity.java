package com.ailever.ainpc;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.webkit.CookieManager;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.window.OnBackInvokedDispatcher;

import java.util.Arrays;

public final class MainActivity extends Activity {
    private static final int CHOOSE_FILE = 9;
    private FrameLayout root;
    private View recovery;
    private WebView web;
    private ValueCallback<Uri[]> pendingFile;

    @Override protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.WHITE);
        if (Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
            root.setOnApplyWindowInsetsListener((view, insets) -> {
                Insets safe = insets.getInsets(WindowInsets.Type.systemBars()
                        | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                view.setPadding(safe.left, safe.top, safe.right, safe.bottom);
                return WindowInsets.CONSUMED;
            });
        }
        recovery = createRecovery();
        recovery.setVisibility(View.GONE);
        root.addView(recovery, fill());
        setContentView(root);
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::navigateBack);
        }
        openService();
    }

    private static FrameLayout.LayoutParams fill() {
        return new FrameLayout.LayoutParams(-1, -1);
    }

    private void openService() {
        recovery.setVisibility(View.GONE);
        if (web == null) {
            web = new WebView(this);
            WebView.setWebContentsDebuggingEnabled(false);
            WebSettings settings = web.getSettings();
            settings.setJavaScriptEnabled(true);
            settings.setDomStorageEnabled(true);
            settings.setAllowFileAccess(false);
            settings.setAllowContentAccess(false);
            settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
            settings.setSupportMultipleWindows(false);
            settings.setJavaScriptCanOpenWindowsAutomatically(false);
            CookieManager.getInstance().setAcceptThirdPartyCookies(web, false);
            web.setWebViewClient(new ServiceClient());
            web.setWebChromeClient(new WebChromeClient() {
                @Override public boolean onShowFileChooser(WebView requester,
                        ValueCallback<Uri[]> callback, FileChooserParams params) {
                    if (requester != web || !ServiceOrigin.allows(requester.getUrl())) return false;
                    completeFile(null);
                    pendingFile = callback;
                    Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT)
                            .addCategory(Intent.CATEGORY_OPENABLE)
                            .setType("*/*")
                            .putExtra(Intent.EXTRA_ALLOW_MULTIPLE,
                                    params.getMode() == FileChooserParams.MODE_OPEN_MULTIPLE);
                    try {
                        startActivityForResult(intent, CHOOSE_FILE);
                    } catch (ActivityNotFoundException ignored) {
                        completeFile(null);
                    }
                    return true;
                }
            });
            root.addView(web, 0, fill());
        }
        web.setVisibility(View.VISIBLE);
        web.loadUrl(ServiceOrigin.URL);
    }

    private View createRecovery() {
        LinearLayout panel = new LinearLayout(this);
        panel.setOrientation(LinearLayout.VERTICAL);
        panel.setGravity(Gravity.CENTER);
        panel.setBackgroundColor(Color.WHITE);
        int pad = (int) (24 * getResources().getDisplayMetrics().density);
        panel.setPadding(pad, pad, pad, pad);
        TextView title = new TextView(this);
        title.setText(R.string.app_name);
        title.setTextSize(22);
        panel.addView(title);
        TextView error = new TextView(this);
        error.setText(R.string.connection_error);
        error.setGravity(Gravity.CENTER);
        error.setPadding(0, pad, 0, pad);
        panel.addView(error);
        Button retry = new Button(this);
        retry.setText(R.string.retry);
        retry.setOnClickListener(v -> openService());
        panel.addView(retry);
        return panel;
    }

    private void showFailure() {
        if (web != null) web.setVisibility(View.INVISIBLE);
        recovery.setVisibility(View.VISIBLE);
    }

    private final class ServiceClient extends WebViewClient {
        @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
            return !ServiceOrigin.allows(request.getUrl().toString());
        }

        @Override public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
            if (request.isForMainFrame()) showFailure();
        }

        @Override public void onReceivedHttpError(WebView view, WebResourceRequest request, WebResourceResponse response) {
            if (request.isForMainFrame() && response.getStatusCode() >= 400) showFailure();
        }

        @Override public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
            completeFile(null);
            root.removeView(view);
            view.destroy();
            web = null;
            showFailure();
            return true;
        }
    }

    @Override protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode != CHOOSE_FILE) return;
        Uri[] selected = WebChromeClient.FileChooserParams.parseResult(resultCode, data);
        if (selected != null) {
            selected = Arrays.stream(selected).filter(uri -> "content".equals(uri.getScheme())).toArray(Uri[]::new);
        }
        completeFile(selected != null && selected.length > 0 ? selected : null);
    }

    private void completeFile(Uri[] result) {
        ValueCallback<Uri[]> callback = pendingFile;
        pendingFile = null;
        if (callback != null) callback.onReceiveValue(result);
    }

    private void navigateBack() {
        if (web != null && recovery.getVisibility() == View.GONE && web.canGoBack()) web.goBack();
        else finish();
    }

    @Override public void onBackPressed() { navigateBack(); }

    @Override protected void onDestroy() {
        completeFile(null);
        if (web != null) {
            root.removeView(web);
            web.destroy();
            web = null;
        }
        super.onDestroy();
    }
}

